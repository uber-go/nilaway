//  Copyright (c) 2023 Uber Technologies, Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

// Package inference implements the inference algorithm in NilAway to automatically infer the
// nilability of the annotation sites.
package inference

import (
	"cmp"
	"encoding/gob"
	"fmt"
	"go/token"
	"slices"
	"strings"

	"go.uber.org/nilaway/annotation"
	"go.uber.org/nilaway/assertion/function/assertiontree"
	"go.uber.org/nilaway/util/analysishelper"
	"go.uber.org/nilaway/util/orderedmap"
	"go.uber.org/nilaway/util/typeshelper"
	"golang.org/x/tools/go/analysis"
)

// conflictHandler defines the interface that handles the conflicts encountered during inference.
// This makes the inference engine independent of the diagnostic generation logic.
type conflictHandler interface {
	AddSingleAssertionConflict(trigger annotation.FullTrigger)
	AddOverconstraintConflict(nilExplanation, nonnilExplanation ExplainedBool)
	AddAdditionalConsumer(nilExplanation, nonnilExplanation ExplainedBool)
}

// Engine is the structure responsible for running the inference: it contains methods to run
// various tasks for the inference and stores an internal map that can be obtained by calling
// Engine.InferredMap.
type Engine struct {
	pass *analysishelper.EnhancedPass
	// inferredMap is the internal inferred map that the engine writes to, it is initialized on the
	// construction of the engine and populated by the "Observe*" methods of the engine. Users
	// should use the Engine.InferredMap() method to obtain the current inferred map.
	inferredMap *InferredMap
	// diagnosticEngine receives all encountered conflicts during inference and eventually
	// generates proper diagnostics from those conflicts.
	diagnosticEngine conflictHandler
	// primitive is the primitivizer that is able to convert full triggers and annotation sites to
	// their primitive forms (see primitive.go).
	primitive *primitivizer
	// controlledTriggersBySite stores controlled triggers in insertion order, with values
	// indicating whether each trigger was activated. Inference depends on this order.
	controlledTriggersBySite map[primitiveSite]*orderedmap.OrderedMap[annotation.FullTrigger, bool]
	// siteReports is reporting-only bookkeeping. inferredMap still stores one canonical
	// DeterminedVal, and alternate explanations are not propagated.
	siteReports map[primitiveSite]*siteReport
	reportOrder []*siteReport
}

// siteReport holds the nil sources and terminal consumers of an overconstrained site.
type siteReport struct {
	nilable           []ExplainedBool
	seenNil           map[string]bool
	seenNonnil        map[token.Position]bool
	canonicalPosition token.Position
	// Pending consumers are checked after ordinary conflicts have been reported.
	pending []ExplainedBool
}

// NewEngine constructs an inference engine that is ready to run inference.
func NewEngine(pass *analysishelper.EnhancedPass, diagnosticEngine conflictHandler) *Engine {
	primitive := newPrimitivizer(pass)
	return &Engine{
		pass:             pass,
		primitive:        primitive,
		inferredMap:      newInferredMap(primitive),
		diagnosticEngine: diagnosticEngine,
	}
}

// InferredMap returns the current inferred annotation map, callers must treat this map as
// read-only and do not directly modify it. Any further updates must be made via the Engine.
func (e *Engine) InferredMap() *InferredMap {
	return e.inferredMap
}

// ObserveUpstream imports all information from upstream dependencies. Specifically, it iterates
// over the direct imports of the passed pass's package, using the Facts mechanism to observe any
// InferredMap's that were computed by multi-package inference for that imported package.
// After importing, we snapshot each site into upstreamMapping so that when more information is
// observed through ObservePackage and Export is called, only the information added locally on top
// of upstreamMapping is exported to ensure minimization of output.
func (e *Engine) ObserveUpstream() {
	var facts []analysis.PackageFact
	for _, packageFact := range e.pass.AllPackageFacts() {
		// We only care about NilAway-related facts here.
		if _, ok := packageFact.Fact.(*InferredMap); ok {
			facts = append(facts, packageFact)
		}
	}

	// `pass.AllPackageFacts()` returns the slice of package facts in _unspecified_ order. Here
	// we sort the facts by package path to ensure deterministic iteration order, which is
	// important for determinism in NilAway since our inference algorithm depends on the order of
	// trigger / site nilability applications.
	slices.SortFunc(facts, func(i, j analysis.PackageFact) int {
		return cmp.Compare(i.Package.Path(), j.Package.Path())
	})

	for _, f := range facts {
		f.Fact.(*InferredMap).OrderedRange(func(site primitiveSite, val InferredVal) bool {
			switch v := val.(type) {
			case *DeterminedVal:
				// Fix as an Explained site any sites that `otherMap` knows are explained
				// This can yield an overconstrainedConflict if the current map disagrees on the
				// value of the site.
				e.observeSiteExplanation(site, v.Bool)
			case *UndeterminedVal:
				// Observe all forward implications from this site.
				for _, p := range v.Implicates.Pairs {
					implicantSite, assertion := p.Key, p.Value
					e.observeImplication(site, implicantSite, assertion)
				}
				// Observe all backward implications from this site.
				for _, p := range v.Implicants.Pairs {
					implicantSite, assertion := p.Key, p.Value
					e.observeImplication(implicantSite, site, assertion)
				}
			}
			return true
		})
	}

	// Snapshot imported sites into upstreamMapping so Export can diff against the upstream
	// baseline without deep-copying OrderedMaps.
	e.inferredMap.snapshotUpstream()
}

// ObserveAnnotations reads annotations that are explicitly set in an annotation.Val, corresponding
// to syntactically provided annotations rather than default values.
func (e *Engine) ObserveAnnotations(pkgAnnotations *annotation.ObservedMap) {
	pkgAnnotations.Range(func(key annotation.Key, isDeep bool, val bool) {
		site := e.primitive.site(key, isDeep)
		if val {
			e.observeSiteExplanation(site, TrueBecauseAnnotation{AnnotationPos: site.Position})
		} else {
			e.observeSiteExplanation(site, FalseBecauseAnnotation{AnnotationPos: site.Position})
		}
	})
}

// funcSiteTriggers collects the indices of the triggers matching a function return site,
// along with whether the function owning the site is error-returning. The latter is needed
// to restrict cross-package always-safe propagation to error-returning functions (see
// FalseBecauseAlwaysSafeErrorReturn).
type funcSiteTriggers struct {
	indices        []int
	isErrReturning bool
}

// isErrReturningRetSite reports whether the function owning the given return site is
// error-returning, as defined by typeshelper.FuncIsErrReturning.
func isErrReturningRetSite(key annotation.Key) bool {
	switch k := key.(type) {
	case *annotation.RetAnnotationKey:
		return typeshelper.FuncIsErrReturning(k.FuncDecl.Signature())
	case *annotation.CallSiteRetAnnotationKey:
		return typeshelper.FuncIsErrReturning(k.FuncDecl.Signature())
	default:
		return false
	}
}

// mapGuardMissingAndReturnToFuncSite returns two maps:
// 1. A map with key being the function return site and value being the indices of guard-missing triggers matching the site.
// 2. A map with key being the function return site and value being the indices of return triggers matching the site.
func (e *Engine) mapGuardMissingAndReturnToFuncSite(triggers []annotation.FullTrigger) (map[primitiveSite]funcSiteTriggers, map[primitiveSite]funcSiteTriggers) {
	mapSiteGuardMissing := make(map[primitiveSite]funcSiteTriggers)
	mapSiteReturn := make(map[primitiveSite]funcSiteTriggers)

	for i, trigger := range triggers {
		if p, ok := trigger.Producer.Annotation.(*annotation.GuardMissing); ok {
			if o, ok := p.OldAnnotation.(*annotation.FuncReturn); ok && o.IsFromRichCheckEffectFunc {
				site := e.primitive.site(o.UnderlyingSite(), p.Kind() == annotation.DeepConditional)
				siteTriggers := mapSiteGuardMissing[site]
				siteTriggers.indices = append(siteTriggers.indices, i)
				siteTriggers.isErrReturning = isErrReturningRetSite(o.UnderlyingSite())
				mapSiteGuardMissing[site] = siteTriggers
			}
		}
	}

	for i, trigger := range triggers {
		if c, ok := trigger.Consumer.Annotation.(*annotation.UseAsReturn); ok && c.IsTrackingAlwaysSafe {
			site := e.primitive.site(c.UnderlyingSite(), c.Kind() == annotation.DeepConditional)
			siteTriggers := mapSiteReturn[site]
			siteTriggers.indices = append(siteTriggers.indices, i)
			siteTriggers.isErrReturning = isErrReturningRetSite(c.UnderlyingSite())
			mapSiteReturn[site] = siteTriggers
		}
	}

	return mapSiteGuardMissing, mapSiteReturn
}

// allReturnTriggersNonNil reports whether at least one return trigger was tracked for a
// site and every tracked return trigger is definitely non-nil.
func allReturnTriggersNonNil(triggers []annotation.FullTrigger, indices []int) bool {
	if len(indices) == 0 {
		return false
	}
	for _, index := range indices {
		if triggers[index].Producer.Annotation.Kind() != annotation.Never {
			return false
		}
	}
	return true
}

// ObservePackage observes all the annotations and assertions computed locally about the current
// package. The assertions are sorted based on whether they are already known to trigger without
// reliance on annotation sites, such as `x` in `x = nil; x.f`, which will generate
// `SingleAssertionFailure`s, whether they rely on only a single annotation site, determining that
// annotation site as a <Val>BecauseShallowConstraint by a call to observeSiteExplanation if
// necessary, or whether they rely on two annotation sites, in which case they result in a call to
// observeImplication. Before all assertions are sorted and handled thus, the annotations read for
// the package are iterated over and observed via calls to observeSiteExplanation as a <Val>BecauseAnnotation.
func (e *Engine) ObservePackage(pkgFullTriggers []annotation.FullTrigger) {
	// As Step 1, we do a pre-analysis of "guard missing" triggers to verify if their dereferences are always nil-safe,
	// and hence can be deleted to not report a false positive error. Specifically, this analyis of "always safe" paths
	// is focussed on the rich check effect functions, namely error returning functions and ok-returning functions.
	// The process is to find all guard missing triggers reaching a function return site, and then check if all the return triggers
	// to that function site are non-nil. If so, we can safely delete all the guard-missing triggers for this function site.
	triggersToBeDeleted := make(map[int]bool)
	mapSiteGuardMissing, mapSiteReturn := e.mapGuardMissingAndReturnToFuncSite(pkgFullTriggers)
	for site, guardMissing := range mapSiteGuardMissing {
		if returnTriggers, ok := mapSiteReturn[site]; ok &&
			allReturnTriggersNonNil(pkgFullTriggers, returnTriggers.indices) {
			// If all return triggers are non-nil, then we can safely delete all the guard-missing triggers
			// for this function site.
			for _, index := range guardMissing.indices {
				triggersToBeDeleted[index] = true
			}
		}
	}

	// The guard-missing triggers for a call in another package are not present in this
	// package, so the deletion above cannot help downstream packages: without recording
	// the always-safe conclusion here, it is lost at the package boundary and downstream
	// uses are reported as lacking guarding even when the result is non-nil on every
	// return path (issue #365). Record the conclusion as a determined nonnil value for
	// the return site so that it propagates through the inference facts.
	//
	// This recording is deliberately restricted to error-returning functions.
	// handleErrorReturns creates an always-safe tracking trigger for every return
	// statement, so "all tracked returns are non-nil" covers all returns. In contrast,
	// handleBooleanReturns only tracks returns whose ok value is a compile-time
	// constant; an ok-returning function can still return nil together with a
	// non-constant ok value, and propagating an always-safe conclusion for it would
	// drop genuine nil dereferences downstream.
	// Record the conclusions in trigger order rather than map iteration order:
	// InferredMap preserves insertion order when it exports and encodes facts, so
	// ranging over the map directly would make the encoded package facts differ
	// between identical analyses. Each site's first tracking-trigger index is
	// distinct, so this order is total.
	returnSites := make([]primitiveSite, 0, len(mapSiteReturn))
	for site := range mapSiteReturn {
		returnSites = append(returnSites, site)
	}
	slices.SortFunc(returnSites, func(a, b primitiveSite) int {
		return cmp.Compare(mapSiteReturn[a].indices[0], mapSiteReturn[b].indices[0])
	})
	for _, site := range returnSites {
		returnTriggers := mapSiteReturn[site]
		if !returnTriggers.isErrReturning ||
			!allReturnTriggersNonNil(pkgFullTriggers, returnTriggers.indices) {
			continue
		}
		// Do not override a site that is already determined to be nilable, e.g. by an
		// explicit annotation or an upstream fact: that would manufacture an
		// overconstraint conflict in this package instead of letting the downstream
		// guard-missing trigger report conservatively.
		if val, ok := e.inferredMap.Load(site); ok {
			if determined, ok := val.(*DeterminedVal); ok {
				if determined.Bool.Val() {
					continue
				}
				// The site is already determined non-nil. If that is only because of
				// an explicit nonnil annotation, preserve the always-safe conclusion
				// alongside it by relabeling the site: the two explanations agree on
				// the value, so this changes no inference outcome, but downstream
				// packages recognize the always-safe label (and only that label) as
				// license to drop guard-missing triggers. Without the relabel, an
				// annotated always-safe result would still be reported downstream
				// whenever the error is ignored, because observeSiteExplanation
				// keeps the first of two agreeing explanations.
				if _, isAnnotation := determined.Bool.(FalseBecauseAnnotation); isAnnotation {
					e.inferredMap.StoreDetermined(site, FalseBecauseAlwaysSafeErrorReturn{ReturnPos: site.Position})
				}
				continue
			}
		}
		e.observeSiteExplanation(site, FalseBecauseAlwaysSafeErrorReturn{ReturnPos: site.Position})
	}

	// Symmetrically, delete guard-missing triggers in this package for return sites
	// that an upstream package proved always non-nil in the sense above. The
	// error-returning check is repeated here so that this deletion can never apply to
	// an ok-returning function, even if such a fact were somehow imported.
	for site, guardMissing := range mapSiteGuardMissing {
		if !guardMissing.isErrReturning {
			continue
		}
		val, ok := e.inferredMap.Load(site)
		if !ok {
			continue
		}
		determined, ok := val.(*DeterminedVal)
		if !ok || determined.Bool.Val() {
			continue
		}
		if _, ok := determined.Bool.(FalseBecauseAlwaysSafeErrorReturn); !ok {
			continue
		}
		for _, index := range guardMissing.indices {
			triggersToBeDeleted[index] = true
		}
	}

	// Add all placeholder UseAsReturnForAlwaysSafePath triggers to triggersToBeDeleted
	for _, returnTriggers := range mapSiteReturn {
		for _, index := range returnTriggers.indices {
			triggersToBeDeleted[index] = true
		}
	}

	// Filter out the triggers that are to be deleted.
	pkgFullTriggers = slices.DeleteFunc(pkgFullTriggers, func(t annotation.FullTrigger) bool {
		index := slices.Index(pkgFullTriggers, t)
		return triggersToBeDeleted[index]
	})

	// Separate out triggers with UseAsNonErrorRetDependentOnErrorRetNilability consumer from other triggers.
	// This is needed since whether UseAsNonErrorRetDependentOnErrorRetNilability triggers should be fired
	// is dependent on their corresponding UseAsErrorRetWithNilabilityUnknown triggers. By this separation,
	// we can process all other triggers, including UseAsErrorRetWithNilabilityUnknown, first, and once
	// their nilability status is known, then filter out the unnecessary UseAsNonErrorRetDependentOnErrorRetNilability
	// triggers, and run the pkg inference process again only for the remainder triggers.
	// Steps 2--4 below depict this approach in more detail.
	var (
		nonErrRetTriggers []annotation.FullTrigger
		// In most cases all triggers will be stored in otherTriggers, so we set a proper capacity.
		otherTriggers = make([]annotation.FullTrigger, 0, len(pkgFullTriggers))
	)

	for _, t := range pkgFullTriggers {
		if _, ok := t.Consumer.Annotation.(*annotation.UseAsNonErrorRetDependentOnErrorRetNilability); ok {
			nonErrRetTriggers = append(nonErrRetTriggers, t)
		} else {
			otherTriggers = append(otherTriggers, t)
		}
	}

	// Step 2: build the inference map based on `otherTriggers` and incorporate those assertions into the `inferredAnnotationMap`
	otherControlled := e.buildPkgInferenceMap(otherTriggers)

	// Step 3: run error return handling procedure to filter out redundant triggers based on the error contract, and
	// keep only those UseAsNonErrorRetDependentOnErrorRetNilability triggers that are not deleted.
	// Call FilterTriggersForErrorReturn to filter triggers for inter-procedural error return handling.
	_, delTriggers := assertiontree.FilterTriggersForErrorReturn(
		pkgFullTriggers,
		func(p *annotation.ProduceTrigger) assertiontree.ProducerNilability {
			kind := p.Annotation.Kind()
			if kind == annotation.Conditional || kind == annotation.DeepConditional {
				site := p.Annotation.UnderlyingSite()
				if site == nil {
					panic(fmt.Sprintf("no underlying site found for conditional trigger %v", p))
				}

				isDeep := kind == annotation.DeepConditional
				primitive := e.primitive.site(site, isDeep)
				if val, ok := e.inferredMap.Load(primitive); ok {
					if vType, ok := val.(*DeterminedVal); ok {
						if !vType.Bool.Val() {
							return assertiontree.ProducerIsNonNil
						}
						return assertiontree.ProducerIsNil
					}
				}
				// We reach here if `primitive` site is
				// - present in `inferredMap` but UndeterminedVal, or
				// - not present in `inferredMap`, implying undetermined.
				//
				// At this point we consider undetermined sites producer site as non-nil, based on the following:
				// (a) the inference algorithm does not propagate non-nil values forward
				// (b) the processing of the sites under question (i.e., error return sites) are allowed to be processed first in step 1 above
				//
				// This above assumption works favorably in most of the cases, except the one demonstrated in
				// `testdata/errorreturn/inference/downstream.go`, for instance, where it leads to a false negative.
				return assertiontree.ProducerIsNonNil
			}

			// In all other cases, return ProducerNilabilityUnknown to indicate that all we
			// know at this point is that `p` is nilable, which means that it could be nil but
			// is not guaranteed to be always nil nor non-nil.
			return assertiontree.ProducerNilabilityUnknown
		})

	filteredTriggers := nonErrRetTriggers
	// Remove deleted triggers from nonErrRetTriggers (if needed).
	if len(delTriggers) != 0 {
		filteredTriggers = make([]annotation.FullTrigger, 0, len(nonErrRetTriggers))
		for _, t := range nonErrRetTriggers {
			if !delTriggers[t] {
				filteredTriggers = append(filteredTriggers, t)
			}
		}
	}

	// Step 4: run the inference building process for only the remaining UseAsNonErrorRetDependentOnErrorRetNilability triggers, and collect assertions
	filteredControlled := e.buildPkgInferenceMap(filteredTriggers)

	if len(e.siteReports) != 0 {
		e.replayConsumerTriggers(otherTriggers, otherControlled)
		e.replayConsumerTriggers(filteredTriggers, filteredControlled)
		for _, report := range e.reportOrder {
			e.flushAdditionalConsumers(report)
		}
	}
}

// replayConsumerTriggers recovers consumers observed before a conflict from the input triggers.
// Controlled triggers are replayed only if they were activated in their inference phase.
func (e *Engine) replayConsumerTriggers(
	triggers []annotation.FullTrigger,
	controlled map[primitiveSite]*orderedmap.OrderedMap[annotation.FullTrigger, bool],
) {
	for _, trigger := range triggers {
		cKind := trigger.Consumer.Annotation.Kind()
		if cKind == annotation.Always {
			switch trigger.Consumer.Annotation.(type) {
			case *annotation.PtrLoad, *annotation.FldAccess:
			default:
				continue
			}
		}
		pKind := trigger.Producer.Annotation.Kind()
		if pKind != annotation.Conditional && pKind != annotation.DeepConditional {
			continue
		}
		key := trigger.Producer.Annotation.UnderlyingSite()
		if key == nil {
			continue
		}
		report, ok := e.siteReports[e.primitive.site(key, pKind == annotation.DeepConditional)]
		if !ok {
			continue
		}
		if trigger.Controlled() {
			controller := e.primitive.site(trigger.Controller, false)
			if activated, ok := controlled[controller]; !ok || !activated.Value(trigger) {
				continue
			}
		}

		switch cKind {
		case annotation.Always:
			e.queueAdditionalConsumer(report, FalseBecauseShallowConstraint{
				ExternalAssertion: e.primitive.fullTrigger(trigger),
			})
		case annotation.Conditional, annotation.DeepConditional:
			key := trigger.Consumer.Annotation.UnderlyingSite()
			if key == nil {
				continue
			}
			consumer := e.primitive.site(key, cKind == annotation.DeepConditional)
			val, _ := e.inferredMap.Load(consumer)
			if determined, ok := val.(*DeterminedVal); ok && !determined.Bool.Val() {
				e.queueAdditionalConsumer(report, FalseBecauseDeepConstraint{
					InternalAssertion: e.primitive.fullTrigger(trigger),
					DeeperExplanation: determined.Bool,
				})
			}
		}
	}
}

func (e *Engine) buildPkgInferenceMap(
	triggers []annotation.FullTrigger,
) map[primitiveSite]*orderedmap.OrderedMap[annotation.FullTrigger, bool] {
	// Map each site to all the triggers controlled by the site
	controlledTgsBySite := map[primitiveSite]*orderedmap.OrderedMap[annotation.FullTrigger, bool]{}
	for _, trigger := range triggers {
		if !trigger.Controlled() {
			continue
		}
		// controller is a CallSiteParamAnnotationKey (or CallSiteRecvAnnotationKey), which must be
		// enclosed in an ArgPass (or RecvPass) consumer, which Kind() method returns Conditional
		// which is not deep. Thus, we pass false here.
		site := e.primitive.site(trigger.Controller, false)
		ts, ok := controlledTgsBySite[site]
		if !ok {
			ts = orderedmap.New[annotation.FullTrigger, bool]()
			controlledTgsBySite[site] = ts
		}
		ts.Store(trigger, false)
	}
	e.controlledTriggersBySite = controlledTgsBySite

	for _, trigger := range triggers {
		// As the initial status, the controlled triggers are skipped and NilAway just pretends not
		// to see them. Those controlled triggers will be activated and encoded into the inference
		// map when the sites controlling them are assigned to proper values.
		if trigger.Controlled() {
			continue
		}
		e.buildFromSingleFullTrigger(trigger)
	}
	return controlledTgsBySite
}

func (e *Engine) buildFromSingleFullTrigger(trigger annotation.FullTrigger) {
	pKind, cKind := trigger.Producer.Annotation.Kind(), trigger.Consumer.Annotation.Kind()
	pSite, cSite := trigger.Producer.Annotation.UnderlyingSite(), trigger.Consumer.Annotation.UnderlyingSite()
	// NilAway does not know that (kind == Conditional || DeepConditional) => (site != nil),
	// so we have to add some redundant checks in the corresponding cases to give some hints.
	// TODO: remove those redundant nilness checks for sites.
	switch {
	case pKind == annotation.Always && cKind == annotation.Always:
		// Producer always produces nilable value -> consumer always consumes nonnil value.
		// We simply generate a failure for this case.
		e.diagnosticEngine.AddSingleAssertionConflict(trigger)

	case pKind == annotation.Always && (cKind == annotation.Conditional || cKind == annotation.DeepConditional):
		// Producer always produces nilable value -> consumer unknown.
		// We propagate nilable to this consumer site.
		if cSite == nil {
			panic("trigger is conditional but the underlying site is nil")
		}
		site := e.primitive.site(cSite, cKind == annotation.DeepConditional)
		e.observeSiteExplanation(site, TrueBecauseShallowConstraint{
			ExternalAssertion: e.primitive.fullTrigger(trigger),
		})

	case (pKind == annotation.Conditional || pKind == annotation.DeepConditional) && (cKind == annotation.Always):
		// Producer unknown -> consumer always consumes nonnil value.
		// We propagate nonnil to the producer site.
		if pSite == nil {
			panic("trigger is conditional but the underlying site is nil")
		}
		site := e.primitive.site(pSite, pKind == annotation.DeepConditional)
		e.observeSiteExplanation(site, FalseBecauseShallowConstraint{
			ExternalAssertion: e.primitive.fullTrigger(trigger),
		})

	case (pKind == annotation.Conditional || pKind == annotation.DeepConditional) &&
		(cKind == annotation.Conditional || cKind == annotation.DeepConditional):
		// Producer unknown -> consumer unknown.
		// We store this implication in our map as UndeterminedBool.
		if pSite == nil || cSite == nil {
			panic("trigger is conditional but the underlying site is nil")
		}
		producer := e.primitive.site(pSite, pKind == annotation.DeepConditional)
		consumer := e.primitive.site(cSite, cKind == annotation.DeepConditional)

		e.observeImplication(producer, consumer, e.primitive.fullTrigger(trigger))
	}
}

// observeSiteExplanation augments inferred map with a definite value for the passed
// site `site` - the definite value being given as the ExplainedBool `siteExplained`. Any conflicts
// encountered during the inference are stored internally and will be available when the inferred
// map is retrieved via `Engine.InferredMap`.There are three cases for what can happen when this
// call is made. If the site is not already mapped to an InferredVal of any kind, then a mapping to
// an DeterminedVal for the passed ExplainedBool is simply added - indicating that we now we have
// fixed the value of this site. If the site is already mapped to an DeterminedVal, then we check
// if that ExplainedBool agrees with the passed one. If it does, inference is unchanged: the
// canonical DeterminedVal is kept, this explanation is not propagated, and controlled triggers are
// not activated. Additional terminal consumers are recovered after inference.
// Finally, if we discover that the site targeted by this call is currently mapped to an
// UndeterminedVal then we update the mapping to a definite DeterminedVal in accordance with the
// passed ExplainedBool, _and_ we walk the graph (forward if determining the site to be true
// (nilable), backwards if determining the site to be false (nonnil)), recursively calling
// observeSiteExplanation to determine all sites that must be determined from our knowledge of this
// call in the context of the current implication graph. Only that canonical explanation is
// propagated; alternate explanations stay local to the site that observed them.
func (e *Engine) observeSiteExplanation(site primitiveSite, siteExplained ExplainedBool) {
	val, ok := e.inferredMap.Load(site)
	if !ok {
		e.storeDeterminedAndActivateControlledTriggers(site, siteExplained)
		return
	}
	if val == nil {
		panic(fmt.Sprintf("nil value stored in inferred map for site %v", site))
	}

	// If the site exists in the inferred map, there are two cases:
	// (1) a determined value (*DeterminedVal) exists: we check if the new value agrees with the
	//     existing value and create failures if not. Agreeing values do not replace the canonical
	//     explanation and are not propagated.
	// (2) an undetermined value (*UndeterminedVal) exists: this site is now determined, and
	//     we should propagate this value to its implicates and implicants.
	switch v := val.(type) {
	case *DeterminedVal:
		if v.Bool.Val() == siteExplained.Val() {
			return
		}
		trueExplanation, falseExplanation := v.Bool, siteExplained
		if !v.Bool.Val() {
			trueExplanation, falseExplanation = siteExplained, v.Bool
			if _, explicit := v.Bool.(FalseBecauseAnnotation); !explicit {
				e.recordConsumerConflict(site, trueExplanation, falseExplanation)
			}
		}
		e.diagnosticEngine.AddOverconstraintConflict(trueExplanation, falseExplanation)
		e.activateControlledTriggers(site, siteExplained)

	case *UndeterminedVal:
		e.storeDeterminedAndActivateControlledTriggers(site, siteExplained)

		// Propagate the nilability of this site to its downstream constraints (for nilable value)
		// or its upstream constraints (for nonnil value).
		if siteExplained.Val() {
			for _, p := range v.Implicates.Pairs {
				implicateSite, assertion := p.Key, p.Value
				e.observeSiteExplanation(implicateSite, TrueBecauseDeepConstraint{
					InternalAssertion: assertion,
					DeeperExplanation: siteExplained,
				})
			}
		} else {
			for _, p := range v.Implicants.Pairs {
				implicantSite, assertion := p.Key, p.Value
				e.observeSiteExplanation(implicantSite, FalseBecauseDeepConstraint{
					InternalAssertion: assertion,
					DeeperExplanation: siteExplained,
				})
			}
		}
	}
}

// recordConsumerConflict records nil paths that may have hidden agreeing consumers.
func (e *Engine) recordConsumerConflict(site primitiveSite, nilable, canonical ExplainedBool) {
	if crossesInterfaceAffiliation(nilable) {
		return
	}
	report := e.siteReports[site]
	if report == nil {
		report = &siteReport{
			canonicalPosition: deepestExplanation(canonical).Position(),
			seenNil:           make(map[string]bool),
			seenNonnil:        make(map[token.Position]bool),
		}
		if e.siteReports == nil {
			e.siteReports = make(map[primitiveSite]*siteReport)
		}
		e.siteReports[site] = report
		e.reportOrder = append(e.reportOrder, report)
	}
	id := nilSourceID(nilable)
	if !report.seenNil[id] {
		report.seenNil[id] = true
		report.nilable = append(report.nilable, nilable)
	}
}

func (e *Engine) queueAdditionalConsumer(report *siteReport, exp ExplainedBool) {
	terminal := deepestExplanation(exp)
	pos := terminal.Position()
	if pos == report.canonicalPosition || report.seenNonnil[pos] {
		return
	}
	_, consumer := terminal.TriggerReprs()
	if located, ok := consumer.(annotation.LocatedRepr); ok {
		consumer = located.Contained
	}
	switch consumer.(type) {
	case annotation.PtrLoadRepr, annotation.FldAccessRepr:
		report.seenNonnil[pos] = true
		report.pending = append(report.pending, exp)
	}
}

func (e *Engine) flushAdditionalConsumers(report *siteReport) {
	for _, exp := range report.pending {
		for _, nilable := range report.nilable {
			e.diagnosticEngine.AddAdditionalConsumer(nilable, exp)
		}
	}
	report.pending = nil
}

// An affiliation joins flows across implementations. A nil result from one implementation
// cannot establish a panic at another call site of the same interface method.
func crossesInterfaceAffiliation(exp ExplainedBool) bool {
	for ; exp != nil; exp = exp.DeeperReason() {
		_, consumer := exp.TriggerReprs()
		if located, ok := consumer.(annotation.LocatedRepr); ok {
			consumer = located.Contained
		}
		switch consumer.(type) {
		case annotation.InterfaceResultFromImplementationRepr, annotation.MethodParamFromInterfaceRepr:
			return true
		}
	}
	return false
}

// nilSourceID identifies a nil explanation, including every node of a deep chain.
// Paths that share an upstream annotation still differ when their own triggers differ, so
// distinct flows are not collapsed. Repeated observation of the same chain compares equal.
func nilSourceID(exp ExplainedBool) string {
	var b strings.Builder
	for exp != nil {
		b.WriteString(explainedNodeID(exp))
		b.WriteByte('|')
		exp = exp.DeeperReason()
	}
	return b.String()
}

// deepestExplanation walks to the end of a deep-constraint chain. Shallow constraints and
// annotations are their own deepest node.
func deepestExplanation(exp ExplainedBool) ExplainedBool {
	for {
		next := exp.DeeperReason()
		if next == nil {
			return exp
		}
		exp = next
	}
}

// explainedNodeID is a stable textual identity for one explanation node.
// A deep constraint's String() renders its whole DeeperExplanation chain, so deep nodes are
// identified by their own value, trigger representations, and position instead. nilSourceID walks
// the chain itself, so the identity of a depth-d chain stays linear in d.
func explainedNodeID(exp ExplainedBool) string {
	pos := exp.Position()
	text := ""
	if exp.DeeperReason() == nil {
		text = exp.String()
	} else {
		producer, consumer := exp.TriggerReprs()
		text = fmt.Sprintf("deep\x00%t\x00%s\x00%s", exp.Val(), stringerText(producer), stringerText(consumer))
	}
	return fmt.Sprintf("%s\x00%s\x00%d\x00%d\x00%d", text, pos.Filename, pos.Line, pos.Column, pos.Offset)
}

// stringerText renders s, or the empty string when s is nil.
func stringerText(s fmt.Stringer) string {
	if s == nil {
		return ""
	}
	return s.String()
}

// storeDeterminedAndActivateControlledTriggers stores the determined value for a site in the
// inference map and if the site has proper value, then all the triggers controlled by this site
// are also activated and will be used to build the inference map.
func (e *Engine) storeDeterminedAndActivateControlledTriggers(site primitiveSite, siteExplained ExplainedBool) {
	e.inferredMap.StoreDetermined(site, siteExplained)
	e.activateControlledTriggers(site, siteExplained)
}

// activateControlledTriggers checks if the site has proper value and activates all the triggers
// controlled by the site `site` if so. This method should be called whenever a site is determined
// to be a new value.
func (e *Engine) activateControlledTriggers(site primitiveSite, siteExplained ExplainedBool) {
	if controlledTgs, ok := e.controlledTriggersBySite[site]; ok && siteExplained.Val() {
		for _, trigger := range controlledTgs.Pairs {
			if !trigger.Value {
				controlledTgs.Store(trigger.Key, true)
			}
			e.buildFromSingleFullTrigger(trigger.Key)
		}
	}
}

// observeImplication augments the inferred map with a new implication discovered as
// the result of an assertion. In particular, we note that all assertions discovered as FullTriggers
// by the assertions or affiliations analyzer are of the form `nilable X -> nilable Y`, so this
// method just takes the `producerSite` X and the `consumerSite` Y to represent the assertion/implication.
//
// There are then two types of significant mutations to the underlying inferred map that can be
// made because of this implication:
//
//   - If either one of the sites is currently determined (i.e. already determined to have a
//     definite nilability as a result of past observations) and that boolean value constrains the
//     other site (for producers, this means it is true (nilable) and for consumers, this means it
//     is false (nonnil)) then we add a definite value for the other site as determined by the
//     fixed boolean site and this assertion, via a call to observeSiteExplanation. Note that this
//     implication yields no useful information if either the existing producer is nonnil or the
//     existing consumer is nilable. Therefore, this method does nothing in such cases.
//
//   - If both sites are undetermined (i.e. both are under-constrained nodes in the implication graph)
//     then we simply ensure that this assertion is present as en edge between them.
func (e *Engine) observeImplication(
	producerSite,
	consumerSite primitiveSite,
	assertion primitiveFullTrigger,
) {
	// When we observe an implication between the producer site (PS) and consumer site (CS), we
	// check their existing values in the inferred map (denoted as P and C) and behave accordingly:
	// * If either P or C is determined, the other site will be determined. Note that we do not
	//   need to continue processing after either case since we are handling the same implication
	//   (i.e., no need to handle P => C and then C => P again). This also ensures that we do not
	//   report duplicate errors when P and C are both determined and have conflicting nilabilities.
	//   Specifically:
	//     * P is nilable => C must be nilable
	//     * P is nonnil => this implication does not yield more information which can be safely discarded
	//     * C is nilable => this implication does not yield more information which can be safely discarded
	//     * C is nonnil => P must be nonnil
	//
	// * If _both_ P and C are "undetermined or does not exist", we should create an implication
	//    edge between PS and CS.

	// Nilable (true) producer => Nilable (true) consumer. We do not care about "ok" here since
	// the "ok" in the type assertion below implies this "ok == true".
	producer, _ := e.inferredMap.Load(producerSite)
	if v, ok := producer.(*DeterminedVal); ok {
		if v.Bool.Val() {
			e.observeSiteExplanation(consumerSite, TrueBecauseDeepConstraint{
				InternalAssertion: assertion,
				DeeperExplanation: v.Bool,
			})
		}
		return
	}

	// Nonnil (false) consumer => Nonnil (false) producer. We do not care about "ok" here since
	// the "ok" in the type assertion below implies this "ok == true".
	consumer, _ := e.inferredMap.Load(consumerSite)
	if v, ok := consumer.(*DeterminedVal); ok {
		if !v.Bool.Val() {
			e.observeSiteExplanation(producerSite, FalseBecauseDeepConstraint{
				InternalAssertion: assertion,
				DeeperExplanation: v.Bool,
			})
		}
		return
	}

	// If we reach here, it means that the existing values for the producer and consumer are
	// undetermined (or non-existent), so we can simply add an implication edge in the graph.
	e.inferredMap.StoreImplication(producerSite, consumerSite, assertion)
}

// gobRegisteredTypes lists, in registration order, the concrete types that may be stored in the
// interface-typed slots of the gob-encoded InferredMap fact (e.g., InferredVal, ExplainedBool,
// and fmt.Stringer values).
//
// The gob type names are assigned sequentially from this slice (see GobRegister). The encoder
// and decoder of the exported facts always run the same binary in supported setups (drivers key
// their fact caches on the analyzer binary), so the exact order is not load-bearing; still,
// prefer appending new entries at the end to keep names stable across versions.
// TestGobRegistrationCompleteness verifies that no type that may be gob-encoded inside the
// exported InferredMap fact is missing from this slice.
var gobRegisteredTypes = []any{
	&DeterminedVal{},
	&UndeterminedVal{},
	FalseBecauseShallowConstraint{},
	FalseBecauseDeepConstraint{},
	FalseBecauseAnnotation{},
	TrueBecauseShallowConstraint{},
	TrueBecauseDeepConstraint{},
	TrueBecauseAnnotation{},

	annotation.PtrLoadRepr{},
	annotation.MapAccessRepr{},
	annotation.MapWrittenToRepr{},
	annotation.SliceAccessRepr{},
	annotation.FldAccessRepr{},
	annotation.UseAsErrorResultRepr{},
	annotation.FldAssignRepr{},
	annotation.GlobalVarAssignRepr{},
	annotation.ArgPassRepr{},
	annotation.InterfaceResultFromImplementationRepr{},
	annotation.MethodParamFromInterfaceRepr{},
	annotation.UseAsReturnRepr{},
	annotation.SliceAssignRepr{},
	annotation.ArrayAssignRepr{},
	annotation.PtrAssignRepr{},
	annotation.MapAssignRepr{},
	annotation.DeepAssignPrimitiveRepr{},
	annotation.ParamAssignDeepRepr{},
	annotation.FuncRetAssignDeepRepr{},
	annotation.VariadicParamAssignDeepRepr{},
	annotation.FieldAssignDeepRepr{},
	annotation.GlobalVarAssignDeepRepr{},
	annotation.LocalVarAssignDeepRepr{},
	annotation.ChanSendRepr{},
	annotation.ArgPassDeepRepr{},
	annotation.UseAsReturnDeepRepr{},

	annotation.TriggerIfNilableRepr{},
	annotation.TriggerIfDeepNilableRepr{},
	annotation.ProduceTriggerTautologyRepr{},
	annotation.ProduceTriggerNeverRepr{},
	annotation.PositiveNilCheckRepr{},
	annotation.NegativeNilCheckRepr{},
	annotation.ConstNilRepr{},
	annotation.NoVarAssignRepr{},
	annotation.FuncParamRepr{},
	annotation.VariadicFuncParamRepr{},
	annotation.TrustedFuncNilableRepr{},
	annotation.TrustedFuncNonnilRepr{},
	annotation.FldReadRepr{},
	annotation.FuncReturnRepr{},
	annotation.FuncValReturnRepr{},
	annotation.MethodReturnRepr{},
	annotation.MethodResultReachesInterfaceRepr{},
	annotation.InterfaceParamReachesImplementationRepr{},
	annotation.GlobalVarReadRepr{},
	annotation.MapReadRepr{},
	annotation.SliceReadRepr{},
	annotation.ArrayReadRepr{},
	annotation.PtrReadRepr{},
	annotation.ChanRecvRepr{},
	annotation.FuncParamDeepRepr{},
	annotation.VariadicFuncParamDeepRepr{},
	annotation.FuncReturnDeepRepr{},
	annotation.FldReadDeepRepr{},
	annotation.LocalVarReadDeepRepr{},
	annotation.GlobalVarReadDeepRepr{},
	annotation.GuardMissingRepr{},
	annotation.UseAsFldOfReturnRepr{},
	annotation.ArgFldPassRepr{},
	annotation.ParamFldReadRepr{},
	annotation.UnassignedFldRepr{},
	annotation.FldEscapeRepr{},
	annotation.LocatedRepr{},
	annotation.UseAsErrorRetWithNilabilityUnknownRepr{},
	annotation.UseAsNonErrorRetDependentOnErrorRetNilabilityRepr{},
	annotation.MethodRecvRepr{},
	annotation.RecvPassRepr{},
	annotation.MethodRecvDeepRepr{},
	annotation.FldReturnRepr{},
	annotation.StructFieldNilRepr{},
	annotation.StructFieldFromContextRepr{},
	annotation.StructFieldToContextRepr{},
	annotation.BlankVarReturnRepr{},
	annotation.ConsumeTriggerTautologyRepr{},
	annotation.TriggerIfNonNilRepr{},
	annotation.TriggerIfDeepNonNilRepr{},

	FalseBecauseAlwaysSafeErrorReturn{},
}

// GobRegister must be called in an `init` function before attempting to run any procedure that can
// deal with InferredAnnotationMaps as Facts. If not, gob encoding/decoding will be unable to handle
// the data structures.
// The called function RegisterName maintains an internal mapping to ensure that the
// association between names and structs is bijective
func GobRegister() {
	var curr rune
	nextStr := func() string {
		out := string(curr)
		curr++
		if curr > 255 {
			panic("ERROR: too many strings requested")
		}
		return out
	}

	for _, v := range gobRegisteredTypes {
		gob.RegisterName(nextStr(), v)
	}
}
