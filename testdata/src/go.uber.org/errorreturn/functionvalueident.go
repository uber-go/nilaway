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
This is a test for checking that calls through function values held in plain variables (e.g., a
parameter or a package-level variable, called as `g()`) receive the same guarding semantics as
calls through struct fields of function type: results other than the error are safe to dereference
only on the non-error path.
*/

package errorreturn

// guarded: the dereference happens only on the non-error path, so it is safe for a parameter
func guardedFuncValueParam(g func() (*int, error)) {
	v, err := g()
	if err != nil {
		return
	}
	_ = *v
}

// ignored: the error return is dropped entirely for a function value passed as a parameter
func ignoredErrFuncValueParam(g func() (*int, error)) {
	v, _ := g()
	_ = *v //want "lacking guarding"
}

// a function value stored in a package-level variable behaves the same way
var packageFuncValue = func() (*int, error) { return nil, nil }

func ignoredErrFuncValuePackageVar() {
	v, _ := packageFuncValue()
	_ = *v //want "lacking guarding"
}
