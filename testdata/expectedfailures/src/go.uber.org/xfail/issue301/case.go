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

package issue301

// https://github.com/uber-go/nilaway/issues/301
// The constructor sets the value interface to nil; get returns that nil interface.
type accessor interface{ get() value }

type value interface{ use() value }

type implementation struct{ field value }

func (i implementation) get() value { return i.field }

func newAccessor() accessor { return &implementation{field: nil} }

func callThroughAccessor() {
	a := newAccessor()
	v := a.get()
	_ = v.use() // xfail:fn
}
