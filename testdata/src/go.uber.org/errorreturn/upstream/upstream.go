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

// Upstream package
package upstream

type Callback interface {
	GetErrorObj() error
}

// note: Unexported
func problem(cb Callback) (*int, error) {
	err := cb.GetErrorObj()
	return nil, err
}

func EntryPoint(cb Callback) *int {
	v, err := problem(cb)
	if err != nil {
		i := 0
		return &i
	}
	return v
}

// Result is the non-error result type for the cross-package always-safe
// error-return cases below (see issue #365).
type Result struct {
	V    int
	Next *Result
}

type resultError struct{}

func (*resultError) Error() string {
	return "error"
}

// NewNonNilResult always returns a non-nil result, including on the path
// where it also returns a non-nil error.
func NewNonNilResult(i int) (*Result, error) {
	result := &Result{}
	if i > 0 {
		return result, &resultError{}
	}
	return result, nil
}

// NewNonNilResultWithUnknownError always returns a non-nil result, including
// on the path where the returned error's nilability is unknown.
func NewNonNilResultWithUnknownError(i int, err error) (*Result, error) {
	result := &Result{}
	if i > 0 {
		return result, err
	}
	return result, nil
}

// NewPossiblyNilResult is the control case: it can return a nil result
// together with a non-nil error, so unguarded downstream uses must still be
// reported.
func NewPossiblyNilResult(i int) (*Result, error) {
	if i > 0 {
		return nil, &resultError{}
	}
	return &Result{}, nil
}

// NewNonNilResultNamedReturn is the named-return form of NewNonNilResult.
func NewNonNilResultNamedReturn(i int) (result *Result, err error) {
	result = &Result{}
	if i > 0 {
		err = &resultError{}
	}
	return
}

// Factory provides the method form of NewNonNilResult.
type Factory struct{}

// NewNonNilResult always returns a non-nil result, including on the path
// where it also returns a non-nil error.
func (Factory) NewNonNilResult(i int) (*Result, error) {
	result := &Result{}
	if i > 0 {
		return result, &resultError{}
	}
	return result, nil
}

// NewNonNilAndPossiblyNilResults always returns a non-nil first result, but
// its second result can be nil when an error is returned. The always-safe
// conclusion must apply per result site, not to the whole function.
func NewNonNilAndPossiblyNilResults(i int) (*Result, *Result, error) {
	if i > 0 {
		return &Result{}, nil, &resultError{}
	}
	return &Result{}, &Result{}, nil
}

// NewResultWithOk is the boolean-return counterpart. The second return has a
// non-constant ok value, so handleBooleanReturns does not create an
// always-safe tracking trigger for the nil result returned there. The
// always-safe conclusion must therefore not be propagated for ok-returning
// functions: downstream dereferences must still be reported.
func NewResultWithOk(i int) (*Result, bool) {
	if i > 0 {
		return &Result{}, true
	}
	ok := i == 0
	return nil, ok
}

// NewResultViaCallback can return a nil result from the callback, so the
// non-nil result on the other path must not make the result always-safe:
// the multi-value `return cb()` path has to be tracked as well.
func NewResultViaCallback(i int, cb func() (*Result, error)) (*Result, error) {
	if i > 0 {
		return &Result{}, &resultError{}
	}
	return cb()
}

// NewResultWithBlankNamedResult returns a nil result on the bare-return
// path, since a blank named result is never assigned. That path must be
// tracked even though the result has no name.
func NewResultWithBlankNamedResult(i int) (_ *Result, err error) {
	if i > 0 {
		return &Result{}, &resultError{}
	}
	return
}

// NewResultWithDeferredMutation returns a nil result because the deferred
// closure runs after the return values are set and overwrites the named
// result. The pre-defer value must not be treated as always-safe.
func NewResultWithDeferredMutation(i int) (result *Result, err error) {
	result = &Result{}
	defer func() { result = nil }()
	if i > 0 {
		err = &resultError{}
	}
	return
}

// NewAnnotatedNonNilResult always returns a non-nil result and says so with
// an annotation. The always-safe conclusion must be preserved alongside
// the annotation so downstream packages can still drop the guard-missing
// trigger.
//
// nonnil(result 0)
func NewAnnotatedNonNilResult(i int) (*Result, error) {
	if i > 0 {
		return &Result{}, &resultError{}
	}
	return &Result{}, nil
}

// NewResultWithDeferredMutationExplicitReturn is the explicit-return form of
// NewResultWithDeferredMutation: the returned values are assigned to the
// named results first, and the deferred closure then overwrites the result.
func NewResultWithDeferredMutationExplicitReturn(i int) (result *Result, err error) {
	defer func() { result = nil }()
	if i > 0 {
		return &Result{}, &resultError{}
	}
	return &Result{}, nil
}

// NewResultWithSyncClosureMutationExplicitReturn assigns nil to the named
// result from a closure that is invoked immediately, so it completes before
// the explicit return assigns the non-nil result. The synchronous closure
// must not be treated as a post-return mutation.
func NewResultWithSyncClosureMutationExplicitReturn(i int) (result *Result, err error) {
	func() { result = nil }()
	if i > 0 {
		return &Result{}, &resultError{}
	}
	return &Result{}, nil
}

// NewResultWithSyncClosureMutationBareReturn returns nil: the immediately
// invoked closure overwrites the named result after its non-nil assignment
// and the bare return then returns that nil value, so the tracked pre-closure
// value must not support an always-safe conclusion.
func NewResultWithSyncClosureMutationBareReturn(i int) (result *Result, err error) {
	result = &Result{}
	func() { result = nil }()
	if i > 0 {
		err = &resultError{}
	}
	return
}

// NewResultWithSyncClosureMutationNamedReturn is the explicit form of
// NewResultWithSyncClosureMutationBareReturn: returning the named result
// itself returns the nil value the synchronous closure assigned.
func NewResultWithSyncClosureMutationNamedReturn(i int) (result *Result, err error) {
	result = &Result{}
	func() { result = nil }()
	if i > 0 {
		return result, &resultError{}
	}
	return result, nil
}

// NewResultWithNestedSyncClosureInDeferredMutation returns nil because the
// immediately invoked closure runs inside a deferred closure, after the
// return values are set.
func NewResultWithNestedSyncClosureInDeferredMutation(i int) (result *Result, err error) {
	defer func() { func() { result = nil }() }()
	if i > 0 {
		return &Result{}, &resultError{}
	}
	return &Result{}, nil
}

// NewResultWithDeferredClosureInSyncClosureMutation assigns nil to the named
// result from a closure deferred inside a synchronous closure, so it runs when
// the synchronous closure returns, before the explicit return assigns the
// non-nil result.
func NewResultWithDeferredClosureInSyncClosureMutation(i int) (result *Result, err error) {
	func() { defer func() { result = nil }() }()
	if i > 0 {
		return &Result{}, &resultError{}
	}
	return &Result{}, nil
}

// NewResultWithGoClosureMutation may return a nil result because the closure
// launched with go can run after the return values are set and overwrite the
// named result.
func NewResultWithGoClosureMutation(i int) (result *Result, err error) {
	go func() { result = nil }()
	if i > 0 {
		return &Result{}, &resultError{}
	}
	return &Result{}, nil
}

// NewResultWithParenthesizedDeferredMutation returns nil because the
// deferred closure overwrites the named result through a parenthesized
// assignment target after the return values are set.
func NewResultWithParenthesizedDeferredMutation(i int) (result *Result, err error) {
	result = &Result{}
	defer func() { (result) = nil }()
	if i > 0 {
		return result, &resultError{}
	}
	return result, nil
}

// NewResultWithParenthesizedAddressTakenResult returns nil because the
// deferred closure overwrites the named result through a pointer taken
// with a parenthesized address operand.
func NewResultWithParenthesizedAddressTakenResult(i int) (result *Result, err error) {
	result = &Result{}
	resultPtr := &(result)
	defer func() { *resultPtr = nil }()
	if i > 0 {
		return result, &resultError{}
	}
	return result, nil
}

// NewResultWithSyncClosureMutationConvertedReturn returns nil: the
// immediately invoked closure overwrites the named result, and the return
// expression reads that result through a conversion.
func NewResultWithSyncClosureMutationConvertedReturn(i int) (result *Result, err error) {
	result = &Result{}
	func() { result = nil }()
	if i > 0 {
		return (*Result)(result), &resultError{}
	}
	return (*Result)(result), nil
}

// NewResultWithSyncClosureMutationConvertedFreshReturn always returns a
// non-nil result: the synchronous closure overwrites the named result, but
// the return expression converts a fresh allocation that does not read it.
func NewResultWithSyncClosureMutationConvertedFreshReturn(i int) (result *Result, err error) {
	func() { result = nil }()
	if i > 0 {
		return (*Result)(&Result{}), &resultError{}
	}
	return (*Result)(&Result{}), nil
}

// NewResultWithSyncClosureMutationFreshContainingReturn always returns a
// non-nil result: the fresh allocation contains the mutated named result,
// but only its Next field can be nil.
func NewResultWithSyncClosureMutationFreshContainingReturn(i int) (result *Result, err error) {
	result = &Result{}
	func() { result = nil }()
	if i > 0 {
		return &Result{Next: result}, &resultError{}
	}
	return &Result{Next: result}, nil
}

// NewResultWithSyncClosureMutationTypeAssertReturn returns nil: the
// immediately invoked closure overwrites the named result, and the return
// expression passes it through a type assertion.
func NewResultWithSyncClosureMutationTypeAssertReturn(i int) (result *Result, err error) {
	result = &Result{}
	func() { result = nil }()
	if i > 0 {
		return any(result).(*Result), &resultError{}
	}
	return any(result).(*Result), nil
}
