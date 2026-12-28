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

// Package diagnostic hosts the diagnostic engine, which is responsible for collecting conflicts
// found during inference and generating user-friendly diagnostics from those conflicts.
package diagnostic

import (
	"cmp"
	"fmt"
	"go/token"
	"slices"
	"strings"

	"go.uber.org/nilaway/annotation"
	"go.uber.org/nilaway/config"
	"go.uber.org/nilaway/inference"
	"go.uber.org/nilaway/util/analysishelper"
	"go.uber.org/nilaway/util/tokenhelper"
	"golang.org/x/tools/go/analysis"
)

// Engine is the main engine for generating diagnostics from conflicts.
type Engine struct {
	pass                *analysishelper.EnhancedPass
	conflicts           []conflict
	additionalConsumers []conflict
	// Files in the driver's file set, keyed by the filenames stored in facts.
	files map[string]*token.File
}

// NewEngine creates a new diagnostic engine.
func NewEngine(pass *analysishelper.EnhancedPass) *Engine {
	files := make(map[string]*token.File)
	pass.Fset.Iterate(func(file *token.File) bool {
		name := tokenhelper.RelToCwd(file.Name())
		// A shared file set may also contain synthetic files added by earlier diagnostics.
		if files[name] == nil {
			files[name] = file
		}
		return true
	})
	return &Engine{pass: pass, files: files}
}

// Diagnostics generates diagnostics from the internally-stored conflicts. The grouping parameter
// controls whether the conflicts with the same nil flow -- the part in the complete nil flow going
// from a nilable source point to the conflict point -- are grouped together (under the first
// diagnostic) for concise reporting. The returned slice of diagnostics are sorted by file names
// and then offsets in the file.
func (e *Engine) Diagnostics(grouping bool) []analysis.Diagnostic {
	// First sort the conflicts by position such that similar conflicts are grouped under the
	// first diagnostic.
	slices.SortFunc(e.conflicts, compareConflictPosition)

	conflicts := e.conflicts
	if grouping {
		// Group conflicts with the same nil path together for concise reporting.
		conflicts = groupConflicts(e.conflicts, e.pass)
	}

	if len(e.additionalConsumers) != 0 {
		conflicts = attachAdditionalConsumers(conflicts, e.conflicts, e.additionalConsumers, grouping)
		if !grouping {
			slices.SortStableFunc(conflicts, compareConflictPosition)
		}
	}

	// Build diagnostics from conflicts. Apply cross-package nolint suppressions here as well.
	nolintResult := e.pass.ResultOf[NoLintAnalyzer].(*analysishelper.Result[[]Range])
	if nolintResult.Err != nil {
		panic(fmt.Sprintf("failed to get nolint ranges: %v", nolintResult.Err))
	}
	nolintRanges := nolintResult.Res

	conf := e.pass.ResultOf[config.Analyzer].(*config.Config)

	diagnostics := make([]analysis.Diagnostic, 0, len(conflicts))
	for _, c := range conflicts {
		if slices.ContainsFunc(nolintRanges, func(r Range) bool {
			return c.position.Filename == r.Filename && c.position.Line >= r.From && c.position.Line <= r.To
		}) {
			continue
		}
		if conf.ExcludeTestFiles && involvesTestFile(c) {
			continue
		}
		diagnostics = append(diagnostics, analysis.Diagnostic{
			Pos:     e.toPos(c.position),
			Message: c.String(),
		})
	}
	return diagnostics
}

func compareConflictPosition(a, b conflict) int {
	if n := cmp.Compare(a.position.Filename, b.position.Filename); n != 0 {
		return n
	}
	return cmp.Compare(a.position.Offset, b.position.Offset)
}

// AddSingleAssertionConflict adds a new single assertion conflict to the engine.
func (e *Engine) AddSingleAssertionConflict(trigger annotation.FullTrigger) {
	producer, consumer := trigger.Reprs(e.pass)
	flow := nilFlow{}
	flow.addNonNilPathNode(producer, consumer)

	position := e.pass.Fset.Position(trigger.Consumer.Expr.Pos())
	// Try to trim the build system prefix (i.e., the current working directory) if present.
	position.Filename = tokenhelper.RelToCwd(position.Filename)
	e.conflicts = append(e.conflicts, conflict{
		position: position,
		flow:     flow,
	})
}

// AddOverconstraintConflict adds a new overconstraint conflict to the engine.
func (e *Engine) AddOverconstraintConflict(nilReason, nonnilReason inference.ExplainedBool) {
	e.conflicts = append(e.conflicts, e.overconstraintConflict(nilReason, nonnilReason))
}

// AddAdditionalConsumer records a dereference recovered after inference.
func (e *Engine) AddAdditionalConsumer(nilReason, nonnilReason inference.ExplainedBool) {
	c := e.overconstraintConflict(nilReason, nonnilReason)
	// Grouped recovery is limited to direct argument flows. Extending transitive flows
	// can give the same primary diagnostic different sets of secondary locations in
	// importing packages or test variants.
	if nilReason.DeeperReason() == nil && nonnilReason.DeeperReason() == nil {
		_, consumer := nilReason.TriggerReprs()
		if loc, ok := consumer.(annotation.LocatedRepr); ok {
			consumer = loc.Contained
		}
		_, c.directArgument = consumer.(annotation.ArgPassRepr)
	}
	e.additionalConsumers = append(e.additionalConsumers, c)
}

func (e *Engine) overconstraintConflict(nilReason, nonnilReason inference.ExplainedBool) conflict {
	flow := nilFlow{}

	// Build nil path by traversing the inference graph from `nilReason` part of the overconstraint failure.
	// (Note that this traversal gives us a backward path from point of conflict to the source of nilability. Hence, we
	// must take this into consideration while printing the flow, which is currently being handled in `addNilPathNode()`.)
	for r := nilReason; r != nil; r = r.DeeperReason() {
		producer, consumer := r.TriggerReprs()
		// We have two cases here:
		// 1. Inferred reason: we have producer and consumer explanations available; use them directly.
		// 2. Explicit annotation: construct the reason from the annotation string.
		if producer != nil && consumer != nil {
			flow.addNilPathNode(producer, consumer)
		} else {
			flow.addNilPathNode(annotation.LocatedRepr{
				Contained: r,
				Location:  e.pass.HumanReadablePosition(r.Position()),
			}, nil)
		}
	}

	// Build nonnil path by traversing the inference graph from `nonnilReason` part of the overconstraint failure.
	// (Note that this traversal is forward from the point of conflict to dereference. Hence, we don't need to make
	// any special considerations while printing the flow.)
	// Different from building the nil path above, here we also want to deduce the position where the error should be reported,
	// i.e., the point of dereference where the nil panic would occur. In NilAway's context this is the last node
	// in the non-nil path. Therefore, we keep updating `c.pos` until we reach the end of the non-nil path.
	var reportPosition token.Position
	for r := nonnilReason; r != nil; r = r.DeeperReason() {
		producer, consumer := r.TriggerReprs()
		position := r.Position()
		// Similar to above, we have two cases here:
		// 1. Inferred reason: we have producer and consumer explanations available; use them directly.
		// 2. Explicit annotation: construct the reason from the annotation string.
		if producer != nil && consumer != nil {
			flow.addNonNilPathNode(producer, consumer)
			reportPosition = position
		} else {
			flow.addNonNilPathNode(annotation.LocatedRepr{
				Contained: r,
				Location:  e.pass.HumanReadablePosition(r.Position()),
			}, nil)
			reportPosition = position
		}
	}

	return conflict{position: reportPosition, flow: flow}
}

// toPos converts a position from inference into a token.Pos for reporting.
func (e *Engine) toPos(position token.Position) token.Pos {
	if file := e.files[position.Filename]; file != nil {
		position.Filename = file.Name()
		// Facts store unadjusted positions. Reuse the original file when its
		// offset still describes the same location, preserving any //line directives.
		if pos := file.Pos(position.Offset); file.PositionFor(pos, false) == position {
			return pos
		}
	}

	// Imported files can have incomplete line tables or be missing entirely
	// for transitive dependencies. AddLineColumnInfo needs an offset inside
	// the file, so one byte is enough to report the saved line and column.
	file := e.pass.Fset.AddFile(position.Filename, -1, 1)
	file.AddLineColumnInfo(0, position.Filename, position.Line, position.Column)
	return file.Pos(0)
}

// involvesTestFile returns true if the conflict's report position or any node position in the
// nil flow originates from a test file (i.e., a file ending with "_test.go").
func involvesTestFile(c conflict) bool {
	return strings.HasSuffix(c.position.Filename, "_test.go") || c.flow.involvesTestFile()
}
