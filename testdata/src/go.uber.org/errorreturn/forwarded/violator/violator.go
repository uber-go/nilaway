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

// Package violator tests that a value that violates the error-return contract is still reported
// when it is forwarded through a parameter to another function (issue #101).
package violator

// forward101 returns its pointer argument unless the error is non-nil.
func forward101(ptr *int, err error) (*int, error) {
	if err != nil {
		return nil, err
	}
	return ptr, nil
}

// violator101 violates the error-return contract: nil pointer with a nil error.
func violator101() (*int, error) {
	return nil, nil
}

// forwardedViolator101 forwards the violating result through forward101's parameter. Checking the
// error does not make the result non-nil, so the dereference below is a nil panic.
func forwardedViolator101() {
	ptr, err := forward101(violator101())
	if err == nil {
		_ = *ptr //want "violator101"
	}
}
