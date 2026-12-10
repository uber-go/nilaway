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
This package aims to test the semantics of functions that return a value of
type "error" as their last result indicating whether they exited abnormally.

These semantics are at least partially a work in progress.
*/

// Package forwarded tests that a nil value forwarded through a parameter is still reported at the
// guarded dereference site of the receiving function's result (issue #101). It is a separate
// package because NilAway's inference is per package, so a violating caller in the same package
// would also affect the results of the safe case in package errorreturn.
package forwarded

// forward101 returns its pointer argument unless the error is non-nil.
func forward101(ptr *int, err error) (*int, error) {
	if err != nil {
		return nil, err
	}
	return ptr, nil
}

// forwardedNil101 passes a literal nil through forward101's parameter. Checking the error does not
// make the result non-nil, so the dereference below is a nil panic.
func forwardedNil101() {
	ptr, err := forward101(nil, nil)
	if err == nil {
		_ = *ptr //want "passed as arg"
	}
}
