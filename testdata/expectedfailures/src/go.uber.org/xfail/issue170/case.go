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

package issue170

// https://github.com/uber-go/nilaway/issues/170
// The range is nonempty. Replace the HTTP call with a local function with the same
// success/error contract; the post-loop guard still guarantees a non-nil response.
type response struct{ body int }

type failure struct{}

func (failure) Error() string { return "failure" }

func get(fail bool) (*response, error) {
	if fail {
		return nil, failure{}
	}
	return &response{}, nil
}

func fetch(failures [2]bool) int {
	var res *response
	var err error
	for _, fail := range failures {
		res, err = get(fail)
		if err == nil {
			break
		}
	}
	if err != nil {
		return 0
	}
	return res.body // xfail:fp
}
