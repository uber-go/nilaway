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

package downstream

import "go.uber.org/contracts/upstream"

func giveNil() {
	r := upstream.NonnilToNonnil(nil)
	print(*r) // want "result 0 of `NonnilToNonnil.*` dereferenced"
}

func giveNonnil() {
	r := upstream.NonnilToNonnil(new(int))
	print(*r)
}

// A receiver contract imported from upstream must not hide the nil that the method returns.
func giveNilRecv() {
	var t *upstream.T
	r := t.Self()
	print(*r) // want "result 0 of `Self.*` dereferenced"
}
