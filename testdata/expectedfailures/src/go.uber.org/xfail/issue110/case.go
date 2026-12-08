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

package issue110

// https://github.com/uber-go/nilaway/issues/110
// Each loop iteration checks the error before reusing the pointer in the next iteration.
type thing struct{ field int }

type failure struct{}

func (failure) Error() string { return "failure" }

func process(p *thing) (*thing, error) {
	if p.field == 0 { // xfail:fp
		return nil, failure{}
	}
	return p, nil
}

func repeat(p *thing) (*thing, error) {
	var err error
	for i := 0; i < 10; i++ {
		if i%2 == 0 {
			p, err = process(p)
		}
		if err != nil {
			return nil, err
		}
	}
	return p, nil
}

func call() { _, _ = repeat(&thing{field: 1}) }
