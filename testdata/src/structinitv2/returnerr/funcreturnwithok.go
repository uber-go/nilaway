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

// The (value, ok) pattern mirrors (value, error): a struct returned alongside a literal `false` is
// never observed by a caller that checks `ok`, so its possibly-nil fields must not poison the
// summary of the `ok == true` path.

func okInitOnTrue(b bool) (*A11, bool) {
	a := &A11{}
	if b {
		a.aptr = new(leaf)
		return a, true
	}
	return a, false
}

func okInitOnTrueNamed(b bool) (a *A11, ok bool) {
	a = &A11{}
	if b {
		a.aptr = new(leaf)
		return a, true
	}
	return a, false
}

func okLiteralInitOnTrue(b bool) (*A11, bool) {
	if b {
		return &A11{aptr: new(leaf)}, true
	}
	return &A11{}, false
}

func okEmptyOnTrue() (*A11, bool) {
	return &A11{}, true
}

func okUnknown(b bool) (*A11, bool) {
	return &A11{}, b
}

func checkOkResults(b bool) {
	if a, ok := okInitOnTrue(b); ok {
		print(a.aptr.ptr)
	}
	if a, ok := okInitOnTrueNamed(b); ok {
		print(a.aptr.ptr)
	}
	if a, ok := okLiteralInitOnTrue(b); ok {
		print(a.aptr.ptr)
	}
	if a, ok := okEmptyOnTrue(); ok {
		print(a.aptr.ptr) //want "field `aptr` of result 0 of `okEmptyOnTrue`"
	}
	if a, ok := okUnknown(b); ok {
		print(a.aptr.ptr) //want "field `aptr` of result 0 of `okUnknown`"
	}
	a, _ := okInitOnTrue(b) // ok ignored: a may be the `false`-path value
	print(a.aptr.ptr)       //want "accessed field `ptr`"
}
