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
	V int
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
