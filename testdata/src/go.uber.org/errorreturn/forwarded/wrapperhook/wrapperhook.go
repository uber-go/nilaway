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

// Package wrapperhook tests the case where a multiply returning error wrapper function is passed as
// the only argument of another call. The error wrapper hook models such a call as returning a single
// non-nil error, so its producers cannot be paired with the parameters of the receiving function
// (issue #101).
package wrapperhook

// wrapErr is an error wrapper: it consumes an error and returns an error as its last result, so the
// hook models its result as non-nil. It returns two values, unlike the producer the hook reports.
func wrapErr(err error) (int, error) {
	return 0, err
}

// takeTwo receives the collapsed results of wrapErr.
func takeTwo(x int, err error) {
	_ = x
	_ = err
}

// passCollapsedHook passes a multiply returning error wrapper call as the only argument of another
// call. The producers reported for the wrapper cannot be paired with takeTwo's parameters, so no
// argument-pass triggers are generated for this call, and the analysis must not fail.
func passCollapsedHook(err error) {
	takeTwo(wrapErr(err))
}
