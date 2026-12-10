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

// This file tests issue #101: passing the results of an error-returning function straight into
// another function must not make the receiving function's guarded dereferences look unguarded.
package errorreturn

import "errors"

func foo101(b bool) (*int, error) {
	if b {
		return nil, errors.New("something happened")
	}
	i := 1
	return &i, nil
}

func checkError101(ptr *int, err error) (*int, error) {
	if err != nil {
		return nil, err
	}
	return ptr, nil
}

// passThrough101 passes the results of an error-returning call as arguments to another
// error-returning call. Both errors are checked, so the dereference is safe.
func passThrough101() {
	ptr, err := checkError101(foo101(false))
	if err != nil {
		return
	}
	_ = *ptr
}
