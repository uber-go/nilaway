//  Copyright (c) 2026 Uber Technologies, Inc.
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

//go:build go1.27

// Package upstream declares a generic type with a generic method. Every expansion of Map yields a
// new instantiation of Optional, so walking the methods of an instance never terminates unless
// instantiations are walked through their origin instead (see primitivizer.upstreamAPISurface).
package upstream

// Optional holds an optional value.
type Optional[T any] struct {
	v  T
	ok bool
}

// Of returns an Optional holding v.
func Of[T any](v T) Optional[T] { return Optional[T]{v: v, ok: true} }

// Get returns a pointer to the held value, or nil if there is none.
func (o Optional[T]) Get() *T {
	if !o.ok {
		return nil
	}
	return &o.v
}

// Map applies f to the held value, if any.
func (o Optional[T]) Map[U any](f func(T) U) Optional[U] {
	if !o.ok {
		return Optional[U]{}
	}
	return Of(f(o.v))
}
