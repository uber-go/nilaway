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

/*
This is a test for checking that calls through function values (e.g., a struct field of function
type, called as `s.f()`) whose signature follows the rich check effect pattern (`(*T, error)`)
receive the same guarding semantics as calls to declared error-returning functions: results other
than the error are safe to dereference only on the non-error path.
*/

package errorreturn

type FuncValueS struct {
	f func() (*int, error)
}

// guarded: the dereference happens only on the non-error path, so it is safe
func guardedFuncValue(s *FuncValueS) {
	v, err := s.f()
	if err != nil {
		return
	}
	_ = *v
}

// unguarded: the error is checked but the dereference is not protected by the check
func unguardedFuncValue(s *FuncValueS) {
	v, err := s.f()
	_ = err
	_ = *v //want "lacking guarding"
}

// ignored: the error return is dropped entirely
func ignoredErrFuncValue(s *FuncValueS) {
	v, _ := s.f()
	_ = *v //want "lacking guarding"
}

// a function value may be declared with a named function type; the guarding semantics must be the
// same as for an unnamed function type
type namedFuncType func() (*int, error)

type NamedFuncValueS struct {
	f namedFuncType
}

// guarded: the dereference happens only on the non-error path, so it is safe for a named function
// type as well
func guardedNamedFuncValue(s *NamedFuncValueS) {
	v, err := s.f()
	if err != nil {
		return
	}
	_ = *v
}

func unguardedNamedFuncValue(s *NamedFuncValueS) {
	v, err := s.f()
	_ = err
	_ = *v //want "lacking guarding"
}

func newFuncValue() func() (*int, error) {
	return func() (*int, error) { return new(int), nil }
}

// a call through a function value returned by another call gives every result a producer
func callReturnedFuncValue() (*int, error) {
	v, err := newFuncValue()()
	if err != nil {
		return nil, err
	}
	return v, nil
}

func useCallReturnedFuncValue() int {
	v, err := callReturnedFuncValue()
	if err != nil {
		return 0
	}
	return *v
}

// the returned function value is unknown, so its first result needs the error guard
func uncheckedReturnedFuncValue() {
	v, _ := newFuncValue()()
	_ = *v //want "lacking guarding"
}

func unguardedReturnedFuncValue() {
	v, err := newFuncValue()()
	_ = err
	_ = *v //want "lacking guarding"
}

// a conversion to a function type yields one function value, not the signature's results
func convertedFuncValue(f func() (*int, error)) {
	g := (func() (*int, error))(f)
	v, err := g()
	if err != nil {
		return
	}
	_ = *v
}
