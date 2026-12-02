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

package issue337

// https://github.com/uber-go/nilaway/issues/337
// Assigning a typed nil to an interface permits dispatch to a method that handles a nil receiver.
type caller interface{ call() }

type nilSafe struct{ field int }

func (s *nilSafe) call() {
	if s == nil {
		return
	}
	_ = s.field
}

func dispatchToNilReceiver() {
	var p *nilSafe
	var c caller = p
	c.call() // xfail:fp
}
