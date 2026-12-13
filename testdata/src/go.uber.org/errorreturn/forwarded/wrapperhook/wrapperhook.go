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

// Package wrapperhook checks that the error wrapper heuristic preserves all results
// when a call returning multiple values is passed directly to another function (issue #575).
package wrapperhook

// wrapErr takes an error but violates the error-return contract by returning two nils.
func wrapErr(err error) (*int, error) {
	return nil, nil
}

func takeTwo(p *int, err error) {
	if err != nil {
		return
	}
	_ = *p //want "wrapErr"
}

func passResults(err error) {
	takeTwo(wrapErr(err))
}
