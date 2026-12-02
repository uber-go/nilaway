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

package issue113

// https://github.com/uber-go/nilaway/issues/113
// An addressable named slice value supplies a non-nil pointer receiver, even when the slice is nil.
type collection []string

func (c *collection) add(s string) {
	*c = append( // xfail:fp
		*c, // xfail:fp
		s,
	)
}

func addToZeroCollection() {
	var c collection
	c.add("item")
}

// The second example exercises a setter that replaces the slice rather than appending to it.
// https://github.com/uber-go/nilaway/issues/113#issuecomment-1822594287
type entries []string

func (e *entries) set(s string) error {
	*e = []string{s} // xfail:fp
	return nil
}

func setZeroEntries() {
	var e entries
	_ = e.set("item")
}
