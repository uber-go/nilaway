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

package returnerr

// A result forwarded from a parameter is still a guarded result of an ok-returning function. When
// the call-site argument cannot be resolved (e.g., a spread multi-result call), the guard must be
// kept so that an unchecked `ok` is still reported.

type P586 struct{ p *int }

func okForwardParam(a *P586, b bool) (*P586, bool) {
	if b {
		return a, true
	}
	return &P586{}, false
}

func okTupleArgs() (*P586, bool) { return nil, true }

func useOkForwardParamTuple() {
	r, _ := okForwardParam(okTupleArgs())
	print(r.p) // want "lacking guarding"
}

func useOkForwardParamDirect() {
	r, _ := okForwardParam(nil, true)
	print(r.p) // want "lacking guarding"
}

func useOkForwardParamChecked() {
	if r, ok := okForwardParam(okTupleArgs()); ok {
		print(*r.p) // want "literal `nil` returned from"
	}
}
