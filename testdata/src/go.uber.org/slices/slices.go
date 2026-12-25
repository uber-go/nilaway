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

/*
This package aims to test nilability behavior surrounding slices
*/
package slices

var aBool = true

var nilableSl []int

// nonnil(nonNilSl)
var nonNilSl []int = []int{1, 2}

var nilablenilableSl [][]int

// nonnil(nonNilnilableSl)
var nonNilnilableSl [][]int = make([][]int, 0)

// nonnil(nilablenonNilSl[])
var nilablenonNilSl [][]int

// nonnil(nonNilnonNilSl)
// nonnil(nonNilnonNilSl[])
var nonNilnonNilSl [][]int = [][]int{{1, 2}}

func testGlobals() int {
	nilableSl = nil
	nilablenonNilSl = nil

	switch 0 {
	case 1:
		return nilableSl[0] //want "sliced into"
	case 2:
		return nonNilSl[0]
	case 3:
		_ = nilablenilableSl[0] //want "sliced into"
		nilablenilableSl = make([][]int, 1)
		nilablenilableSl[0] = nil
		return nilablenilableSl[0][0] //want "sliced into"
	case 4:
		nilablenilableSl = nil
		_ = nilablenilableSl[0] //want "sliced into"
		nilablenilableSl = make([][]int, 1)
		nilablenilableSl[0] = nil
		local := nilablenilableSl[0]
		return local[0] //want "sliced into"
	case 5:
		nonNilnilableSl = make([][]int, 1)
		nonNilnilableSl[0] = nil
		return nonNilnilableSl[0][0] //want "sliced into"
	case 6:
		nonNilnilableSl = make([][]int, 1)
		nonNilnilableSl[0] = nil
		local := nonNilnilableSl[0]
		return local[0] //want "sliced into"
	case 7:
		return nilablenonNilSl[0][0] //want "sliced into"
	case 8:
		local := nilablenonNilSl[0] //want "sliced into"
		return local[0]
	case 9:
		return nonNilnonNilSl[0][0]
	case 10:
		local := nonNilnonNilSl[0]
		return local[0]
	}
	return 0
}

type simpleWrap []int

// nonnil(nonNilWrap)
func testSimpleWrap(nonNilWrap simpleWrap) int {
	var nilableWrap simpleWrap

	if aBool {
		return nilableWrap[0] //want "sliced into"
	} else {
		return nonNilWrap[0]
	}
}

type wrappednilableSl [][]int

// nonnil(wrappednonNilSl[])
type wrappednonNilSl [][]int

// nonnil(nonNilSl, nonNilnilableSl, nonNilnonNilSl)
func testTypedParams(
	nonNilSl []int,
	nilablenilableSl wrappednilableSl,
	nonNilnilableSl wrappednilableSl,
	nonNilnonNilSl wrappednonNilSl,
) int {
	var nilableSl []int
	var nilablenonNilSl wrappednonNilSl

	switch 0 {
	case 1:
		return nilableSl[0] //want "sliced into"
	case 2:
		return nonNilSl[0]
	case 3:
		nilablenilableSl = nil
		_ = nilablenilableSl[0] //want "sliced into"
		nilablenilableSl = make(wrappednilableSl, 1)
		nilablenilableSl[0] = nil
		return nilablenilableSl[0][0] //want "sliced into"
	case 4:
		nilablenilableSl = nil
		_ = nilablenilableSl[0] //want "sliced into"
		nilablenilableSl = make(wrappednilableSl, 1)
		nilablenilableSl[0] = nil
		local := nilablenilableSl[0]
		return local[0] //want "sliced into"
	case 5:
		nonNilnilableSl = make(wrappednilableSl, 1)
		nonNilnilableSl[0] = nil
		return nonNilnilableSl[0][0] //want "sliced into"
	case 6:
		nonNilnilableSl = make(wrappednilableSl, 1)
		nonNilnilableSl[0] = nil
		local := nonNilnilableSl[0]
		return local[0] //want "sliced into"
	case 7:
		return nilablenonNilSl[0][0] //want "sliced into"
	case 8:
		local := nilablenonNilSl[0] //want "sliced into"
		return local[0]
	case 9:
		return nonNilnonNilSl[0][0]
	case 10:
		local := nonNilnonNilSl[0]
		return local[0]
	}
	return 0
}

func lengthCheckAsNilCheckTest() int {
	var a []int

	switch 0 {
	case 1:
		return a[0] //want "sliced into"
	case 2:
		if a != nil {
			return a[0]
		}
	case 3:
		if a == nil {
			return a[0] //want "sliced into"
		}
	case 4:
		if len(a) != 0 {
			return a[0]
		}
	case 5:
		if len(a) == 0 {
			return a[0] //want "sliced into"
		}
	case 6:
		if len(a) > 0 {
			return a[0]
		}
	case 7:
		if len(a) >= 0 {
			return a[0] //want "sliced into"
		}
	case 8:
		if len(a) <= 0 {
			return a[0] //want "sliced into"
		}
	case 9:
		if len(a) < 0 {
			// this can never occur - so just treated as a no-op
			return a[0] //want "sliced into"
		}
	case 10:
		if len(a) != 1 {
			return a[0] //want "sliced into"
		}
	case 11:
		if len(a) == 1 {
			return a[0]
		}
	case 12:
		if len(a) > 1 {
			return a[0]
		}
	case 13:
		if len(a) >= 1 {
			return a[0]
		}
	case 14:
		if len(a) <= 1 {
			return a[0] //want "sliced into"
		}
	case 15:
		if len(a) < 1 {
			return a[0] //want "sliced into"
		}

		// the following cases are the same as above - but flipped

	case 16:
		if nil != a {
			return a[0]
		}
	case 17:
		if nil == a {
			return a[0] //want "sliced into"
		}
	case 18:
		if 0 != len(a) {
			return a[0]
		}
	case 19:
		if 0 == len(a) {
			return a[0] //want "sliced into"
		}
	case 20:
		if 0 < len(a) {
			return a[0]
		}
	case 21:
		if 0 <= len(a) {
			return a[0] //want "sliced into"
		}
	case 22:
		if 0 >= len(a) {
			return a[0] //want "sliced into"
		}
	case 23:
		if 0 > len(a) {
			// this can never occur - so just treated as a no-op
			return a[0] //want "sliced into"
		}
	case 24:
		if 1 != len(a) {
			return a[0] //want "sliced into"
		}
	case 25:
		if 1 == len(a) {
			return a[0]
		}
	case 26:
		if 1 < len(a) {
			return a[0]
		}
	case 27:
		if 1 <= len(a) {
			return a[0]
		}
	case 28:
		if 1 >= len(a) {
			return a[0] //want "sliced into"
		}
	case 29:
		if 1 > len(a) {
			return a[0] //want "sliced into"
		}

	// Checks in loop conditions.
	case 30:
		for i := 0; i < len(a); i++ {
			_ = a[i]
		}
	case 31:
		for i := 0; i < len(a)-1; i++ {
			_ = a[i]
		}
	case 32:
		var b int
		for i := 0; i < len(a)+2+b; i++ {
			_ = a[i]
		}
	case 33:
		var b int
		for i := 0; i+1 < len(a)+2+b; i++ {
			_ = a[i]
		}
	case 34:
		var b int
		for i := 0; i <= len(a)+2+b; i++ {
			_ = a[i]
		}

	// `len(a) - 1 >= 0` implies `len(a) >= 1`, so `a` is non-nil. The same holds for any
	// `len(a) - positive >= 0` or `len(a) + negative >= 0`.
	case 35:
		if len(a)-1 >= 0 {
			return a[0]
		}
	case 36:
		if 0 <= len(a)-1 {
			return a[0]
		}
	case 37:
		if len(a)-1 < 0 {
			return 0
		}
		return a[0]
	case 38:
		if 0 > len(a)-1 {
			return 0
		}
		return a[0]
	case 39:
		if len(a)-5 >= 0 {
			return a[0]
		}
	case 40:
		if len(a)+(-1) >= 0 {
			return a[0]
		}
	case 41:
		if len(a)+(-3) >= 0 {
			return a[0]
		}
	case 42:
		if 0 <= len(a)+(-2) {
			return a[0]
		}
	case 43:
		// `len(a) - 0 >= 0` is always true, so it tells us nothing: `a` may be nil.
		if len(a)-0 >= 0 {
			return a[0] //want "sliced into"
		}
	case 44:
		// `len(a) + 1 >= 0` is always true, so it tells us nothing: `a` may be nil.
		if len(a)+1 >= 0 {
			return a[0] //want "sliced into"
		}
	case 45:
		// `5 - len(a) >= 0` means `len(a) <= 5`, which tells us nothing: `a` may be nil.
		if 5-len(a) >= 0 {
			return a[0] //want "sliced into"
		}
	}
	return 0
}

func lengthCheckByIntExprTest(i int) int {
	var a []int

	var j int
	k := 7
	switch 0 {
	case 1:
		return a[0] //want "sliced into"
	case 2:
		if len(a) > i {
			return a[0]
		}
	case 3:
		if len(a) > j {
			return a[0]
		}
	case 4:
		if len(a) > k {
			return a[0]
		}
	case 5:
		if len(a) >= i {
			return a[0]
		}
	case 6:
		if len(a) >= j {
			return a[0]
		}
	case 7:
		if len(a) >= k {
			return a[0]
		}
	case 8:
		if len(a) < i {
			return a[0] //want "sliced into"
		}
	case 9:
		if len(a) < j {
			return a[0] //want "sliced into"
		}
	case 10:
		if len(a) < k {
			return a[0] //want "sliced into"
		}
	case 11:
		if len(a) <= i {
			return a[0] //want "sliced into"
		}
	case 12:
		if len(a) <= j {
			return a[0] //want "sliced into"
		}
	case 13:
		if len(a) <= k {
			return a[0] //want "sliced into"
		}
	case 14:
		// these cases test that non-literal integers are treated optimistically
		if len(a) == i {
			return a[0]
		}
	case 15:
		if len(a) == j {
			return a[0]
		}
	case 16:
		if len(a) == k {
			return a[0]
		}
	case 17:
		if len(a) != i {
			return a[0] //want "sliced into"
		}
	case 18:
		if len(a) != j {
			return a[0] //want "sliced into"
		}
	case 19:
		if len(a) != k {
			return a[0] //want "sliced into"
		}
	case 20:
		var b int
		if len(a)+2+b > j {
			return a[0]
		}
	case 21:
		var b int
		if len(a)+2+b <= j {
			return 0
		}
		_ = a[0]
	case 22:
		var b int
		if j < len(a)+2+b {
			return a[0]
		}
	case 23:
		var b int
		if j >= len(a)+2+b {
			return 0
		}
		_ = a[0]
	}
	return 0
}

func dummyConsume(interface{}) {}
func dummyBool() bool          { return true }

// this function tests whether we properly interpret double len equality checks
// as producing non-nil - this is technically unsound, but used so often in practice
// that we support it
func testDoubleLenCheck() int {
	var a, b, c, d []int

	switch 0 {
	case 1:
		if dummyBool() {
			return a[0] //want "sliced into"
		}
		if len(a) == len(b) {
			return a[0]
		}
	case 2:
		if dummyBool() {
			return b[0] //want "sliced into"
		}
		if len(a) == len(b) {
			return b[0]
		}
	case 3:
		if len(a) != len(b) {
			return 0
		}
		return a[0]
	case 4:
		if len(a) != len(b) {
			return 0
		}
		return b[0]
	case 5:
		// We will optimistically assume all slices are non-nil.
		if len(a)-len(c) == len(b)*len(d) {
			_, _, _, _ = a[0], b[0], c[0], d[0]
		}
	case 6:
		if len(a)-len(c) != len(b)*len(d) {
			return 0
		}
		// We will optimistically assume all slices are non-nil.
		_, _, _, _ = a[0], b[0], c[0], d[0]
	}
	return 0
}

func testSwitchAsLenCheck() int {
	var a []int

	var i int
	switch len(a) {
	case -1:
		return a[0] //want "sliced into"
	case 0:
		return a[0] //want "sliced into"
	case 1:
		return a[0]
	case 39845978:
		return a[0]
	case i:
		return a[0]
	}
	return 0
}

func testSlicingDoesNotCreateConsumersForNilableSlice() []int {
	var nilA, b []int
	const zero = 0
	switch 0 {
	case 1:
		// [:0]
		b = nilA[:0]
		b = nilA[:1-1]
		b = nilA[:zero]
		b = nilA[:zero+1-1]
	case 2:
		// [0:0]
		b = nilA[0:0]
		b = nilA[1-1 : 0-0]
		b = nilA[zero:zero]
		b = nilA[zero+1-1 : zero+0-0]
	case 3:
		// [0:]
		b = nilA[0:]
		b = nilA[1-1:]
		b = nilA[zero:]
		b = nilA[zero+0-0:]
	case 4:
		// [:]
		b = nilA[:]
	case 5:
		// [0:0:0]
		b = nilA[0:0:0]
		b = nilA[1-1 : 1-1 : 0-0]
		b = nilA[zero:zero:zero]
		b = nilA[zero+1-1 : zero+1-1 : zero+1-1]
	case 6:
		// [:0:0]
		b = nilA[:0:0]
		b = nilA[: 1-1 : 0-0]
		b = nilA[:zero:zero]
		b = nilA[: zero+1-1 : zero+1-1]
	}
	return b
}

// testLengthBoundedSlicingDoesNotCreateConsumersForNilableSlice tests that slicing a nilable slice
// with an index that is provably bounded by the slice's length does not create a consumer trigger,
// since len(x) == 0 for a nil slice forces such an index to zero. See issue #268.
func testLengthBoundedSlicingDoesNotCreateConsumersForNilableSlice() []int {
	var nilA, b []int
	const hundred = 100
	switch 0 {
	case 1:
		// [:len(x)]
		b = nilA[:len(nilA)]
	case 2:
		// [len(x):]
		b = nilA[len(nilA):]
	case 3:
		// [len(x):len(x)]
		b = nilA[len(nilA):len(nilA)]
	case 4:
		// [:min(len(x), n)] -- the original false positive from issue #268. min(...) is
		// length-bounded if any argument is.
		b = nilA[:min(len(nilA), 100)]
		b = nilA[:min(len(nilA), hundred)]
		b = nilA[:min(100, len(nilA))]
		b = nilA[:min(5, len(nilA), 100)]
	case 5:
		// [:min(len(x), n):min(len(x), n)]
		b = nilA[:min(len(nilA), 100):min(len(nilA), 100)]
	case 6:
		// [:max(...)] -- max(...) is length-bounded only if every argument is.
		b = nilA[:max(len(nilA))]                            // single argument
		b = nilA[:max(len(nilA), len(nilA))]                 // all len(x)
		b = nilA[:max(len(nilA), len(nilA), len(nilA))]      // three len(x) args
		b = nilA[:max(min(len(nilA), 5), len(nilA))]         // max with min arg
		b = nilA[:max(len(nilA), min(len(nilA), 100))]       // max with min arg (other order)
		b = nilA[:max(max(len(nilA), len(nilA)), len(nilA))] // nested max
		b = nilA[:max(len(nilA), len(nilA)):max(len(nilA), len(nilA))]
	}
	return b
}

// testLengthBoundedSlicingCreatesConsumer tests that indices not bounded by the sliced slice's
// length still create a consumer trigger. This includes len/cap of a *different* slice (not tied to
// the sliced slice's nilness), and
// max(...) where some argument is not length-bounded.
func testLengthBoundedSlicingCreatesConsumer() []int {
	var nilA, b []int
	other := []int{1, 2, 3}
	n := 1
	switch 0 {
	case 1:
		b = nilA[:len(other)] //want "sliced into"
	case 2:
		b = nilA[:min(len(other), 100)] //want "sliced into"
	case 3:
		b = nilA[:cap(other)] //want "sliced into"
	case 4:
		// max(...) requires every argument to be length-bounded; n and a literal 0 are not, so even
		// though max(len(x), 0) is genuinely zero on nil, we conservatively create a consumer.
		b = nilA[:max(len(nilA), 100)]                //want "sliced into"
		b = nilA[:max(len(nilA), 0)]                  //want "sliced into"
		b = nilA[:max(100, len(nilA))]                //want "sliced into"
		b = nilA[:max(n, len(nilA))]                  //want "sliced into"
		b = nilA[:max(len(nilA), len(other))]         //want "sliced into"
		b = nilA[:max(len(nilA), min(n, 100))]        //want "sliced into"
		b = nilA[:max(min(len(other), 5), len(nilA))] //want "sliced into"
	}
	return b
}

// testCapBoundedSlicingDoesNotCreateConsumers tests that indices bounded by the capacity of the
// sliced slice do not create a consumer trigger when the low index is absent or zero, since
// cap(x) == 0 for a nil slice.
func testCapBoundedSlicingDoesNotCreateConsumers() []int {
	var nilA, b []int
	switch 0 {
	case 1:
		b = nilA[:cap(nilA)]
		b = nilA[0:cap(nilA)]
		b = nilA[:min(cap(nilA), 100)]
		b = nilA[:max(cap(nilA), len(nilA))]
		b = nilA[:len(nilA):cap(nilA)]
	}
	return b
}

// testCapBoundedSlicingWithNonzeroLowIndexCreatesConsumer tests that a cap-bounded index is not
// accepted when the low index may be nonzero for a nonnil slice. The result of such slicing is
// treated as nonnil, so accepting it would hide that slicing a nil slice yields nil.
func testCapBoundedSlicingWithNonzeroLowIndexCreatesConsumer() []int {
	var nilA, b []int
	switch 0 {
	case 1:
		b = nilA[cap(nilA):]                    //want "sliced into"
		b = nilA[min(cap(nilA), 1):]            //want "sliced into"
		b = nilA[len(nilA):cap(nilA)]           //want "sliced into"
		b = nilA[len(nilA):len(nilA):cap(nilA)] //want "sliced into"
	}
	return b
}

// testLengthBoundedSlicingOfSeparateReceivesCreatesConsumer tests that two receives from the same
// channel are not treated as the same slice: in `(<-ch)[:cap(<-ch)]` the receive inside cap may
// take a different, nonnil slice than the possibly nil one being sliced, so the index is not
// bounded by the length of the sliced slice and the slicing still creates a consumer trigger.
// nilable(<-ch)
func testLengthBoundedSlicingOfSeparateReceivesCreatesConsumer(ch chan []int) {
	_ = (<-ch)[:cap(<-ch)]           //want "sliced into"
	_ = (<-ch)[:len(<-ch)]           //want "sliced into"
	_ = (<-ch)[:min(len(<-ch), 100)] //want "sliced into"
}

// testLengthBoundedSlicingWithParensDoesNotCreateConsumers tests that parenthesized forms of the
// length-bounded slicing patterns are still recognized as safe, since the analysis strips
// parentheses around the index expression, the called builtin, the builtin's argument, and the
// sliced expression itself.
func testLengthBoundedSlicingWithParensDoesNotCreateConsumers() []int {
	var nilA, b []int
	switch 0 {
	case 1:
		// Parentheses around the whole index expression.
		b = nilA[:(len(nilA))]
	case 2:
		// Parentheses around the builtin's argument.
		b = nilA[:len((nilA))]
	case 3:
		// Parentheses around the called builtin itself.
		b = nilA[:(len)(nilA)]
	case 4:
		// Parentheses around the sliced expression.
		b = (nilA)[:len(nilA)]
		b = (nilA)[:len((nilA))]
	case 5:
		// Parentheses interleaved within min/max arguments, which are unparened recursively.
		b = nilA[:min((len(nilA)), 100)]
		b = nilA[:min(100, (len(nilA)))]
		b = nilA[:max((len(nilA)), (len(nilA)))]
	}
	return b
}

// testLengthBoundedSlicingWithParensCreatesConsumer tests that stripping parentheses does not make
// an otherwise-unsafe index appear length-bounded: len of a different slice, or a non-len builtin,
// still create a consumer trigger even when wrapped in parentheses.
func testLengthBoundedSlicingWithParensCreatesConsumer() []int {
	var nilA, b []int
	other := []int{1, 2, 3}
	switch 0 {
	case 1:
		b = nilA[:(len(other))] //want "sliced into"
	case 2:
		b = nilA[:len((other))] //want "sliced into"
	case 3:
		b = nilA[:(cap(other))] //want "sliced into"
	}
	return b
}

func testOtherSlicingCreatesConsumerForNilableSlice() []int {
	var nilA, b []int
	l, m, n := 1, 1, 1
	const zero = 0
	switch 0 {
	case 1:
		// [:n]
		b = nilA[:n] //want "sliced into"
	case 2:
		// [n:0]
		b = nilA[n:0]          //want "sliced into"
		b = nilA[n : 1-1]      //want "sliced into"
		b = nilA[n:zero]       //want "sliced into"
		b = nilA[n : zero+1-1] //want "sliced into"
	case 3:
		// [0:n]
		b = nilA[0:n]          //want "sliced into"
		b = nilA[1-1 : n]      //want "sliced into"
		b = nilA[zero:n]       //want "sliced into"
		b = nilA[zero+1-1 : n] //want "sliced into"
	case 4:
		// [m:n]
		b = nilA[m:n] //want "sliced into"
	case 5:
		// [0:0:n]
		b = nilA[0:0:n]                   //want "sliced into"
		b = nilA[1-1 : 1-1 : n]           //want "sliced into"
		b = nilA[zero:zero:n]             //want "sliced into"
		b = nilA[zero+1-1 : zero+1-1 : n] //want "sliced into"
	case 6:
		// [0:n:0]
		b = nilA[0:n:0]                   //want "sliced into"
		b = nilA[1-1 : n : 1-1]           //want "sliced into"
		b = nilA[zero:n:zero]             //want "sliced into"
		b = nilA[zero+1-1 : n : zero+1-1] //want "sliced into"
	case 7:
		// [n:0:0]
		b = nilA[n:0:0]                   //want "sliced into"
		b = nilA[n : 1-1 : 1-1]           //want "sliced into"
		b = nilA[n:zero:zero]             //want "sliced into"
		b = nilA[n : zero+1-1 : zero+1-1] //want "sliced into"
	case 8:
		// [0:m:n]
		b = nilA[0:m:n]            //want "sliced into"
		b = nilA[1-1 : m : n]      //want "sliced into"
		b = nilA[zero:m:n]         //want "sliced into"
		b = nilA[zero+1-1 : m : n] //want "sliced into"
	case 9:
		// [m:0:n]
		b = nilA[m:0:n]            //want "sliced into"
		b = nilA[m : 1-1 : n]      //want "sliced into"
		b = nilA[m:zero:n]         //want "sliced into"
		b = nilA[m : zero+1-1 : n] //want "sliced into"
	case 10:
		// [m:n:0]
		b = nilA[m:n:0]            //want "sliced into"
		b = nilA[m : n : 1-1]      //want "sliced into"
		b = nilA[m:n:zero]         //want "sliced into"
		b = nilA[m : n : zero+1-1] //want "sliced into"
	case 11:
		// [l:m:n]
		b = nilA[l:m:n] //want "sliced into"
	}
	return b
}

func testCertainSlicingCreatesNilProducerForAnySlice() {
	var nilA, nonNilA []int = nil, []int{1}
	m, n := 1, 1
	switch 0 {
	case 1:
		// [:0]
		b := nilA[:0]
		print(b[0]) //want "sliced into"
		c := nonNilA[:0]
		print(c[0]) //want "sliced into"
		// We could test const zero or binary expressions that evaluates to zero as well but I feel
		// the related util function *RootAssertionNode#isZero is well tested in the previous two
		// tests so we don't test again here (and following tests).
	case 2:
		// [0:0]
		b := nilA[0:0]
		print(b[0]) //want "sliced into"
		c := nonNilA[0:0]
		print(c[0]) //want "sliced into"
	case 3:
		// [n:0]
		b := nilA[n:0] //want "sliced into"
		print(b[0])    //want "sliced into"
		c := nonNilA[n:0]
		print(c[0]) //want "sliced into"
	case 4:
		// [0:0:0]
		b := nilA[0:0:0]
		print(b[0]) //want "sliced into"
		c := nonNilA[0:0:0]
		print(c[0]) //want "sliced into"
	case 5:
		// [0:0:n]
		b := nilA[0:0:n] //want "sliced into"
		print(b[0])      //want "sliced into"
		c := nonNilA[0:0:n]
		print(c[0]) //want "sliced into"
	case 6:
		// [n:0:0]
		b := nilA[n:0:0] //want "sliced into"
		print(b[0])      //want "sliced into"
		c := nonNilA[n:0:0]
		print(c[0]) //want "sliced into"
	case 7:
		// [m:0:n]
		b := nilA[m:0:n] //want "sliced into"
		print(b[0])      //want "sliced into"
		c := nonNilA[m:0:n]
		print(c[0]) //want "sliced into"
	}
}

func testCertainSlicingPreserveNilabilityOfOriginalSlice() {
	var nilA, nonNilA []int = nil, []int{1}
	switch 0 {
	case 1:
		// [0:]
		b := nilA[0:]
		print(b[0]) //want "sliced into"
		c := nonNilA[0:]
		print(c[0])
	case 2:
		// [:]
		b := nilA[:]
		print(b[0]) //want "sliced into"
		c := nonNilA[:]
		print(c[0])
	}
}

// testLengthBoundedSlicingPreservesNilabilityOfOriginalSlice tests that length-bounded slicing,
// which does not create a consumer for the sliced slice, still yields a result as nilable as the
// original slice: slicing a nil slice this way gives nil, slicing a nonnil one gives a nonnil slice.
func testLengthBoundedSlicingPreservesNilabilityOfOriginalSlice() {
	var nilA, nonNilA []int = nil, []int{1}
	switch 0 {
	case 1:
		// [:cap(x)]
		b := nilA[:cap(nilA)]
		print(b[0]) //want "sliced into"
		c := nonNilA[:cap(nonNilA)]
		print(c[0])
	case 2:
		// [:len(x)]
		b := nilA[:len(nilA)]
		print(b[0]) //want "sliced into"
		c := nonNilA[:len(nonNilA)]
		print(c[0])
	case 3:
		// [:min(len(x), n)]
		b := nilA[:min(len(nilA), 100)]
		print(b[0]) //want "sliced into"
		c := nonNilA[:min(len(nonNilA), 100)]
		print(c[0])
	case 4:
		// [:len(x):cap(x)]
		b := nilA[:len(nilA):cap(nilA)]
		print(b[0]) //want "sliced into"
		c := nonNilA[:len(nonNilA):cap(nonNilA)]
		print(c[0])
	}
}

// testLengthBoundedLowIndexSlicingTreatsResultAsNonnil pins the behaviour for a length-bounded low
// index, which can be nonzero for a nonnil slice. The slicing creates no consumer, and the result is
// treated as nonnil, because reusing the original slice's path would map b[i] onto nilA[i].
// TODO: give such results the shallow nilability of the original slice without its elements, so
// that the nil index accesses below are reported.
func testLengthBoundedLowIndexSlicingTreatsResultAsNonnil() {
	var nilA []int
	switch 0 {
	case 1:
		b := nilA[len(nilA):]
		print(b[0])
	case 2:
		b := nilA[min(len(nilA), 1):]
		print(b[0])
	}
}

// testLengthBoundedLowBoundSlicingKeepsElementOffset tests that a length-bounded low bound, which
// can be nonzero for a nonnil slice, does not map the result's elements onto the original slice's
// elements at the same index: here t[0] is s[1], which is nonnil, even though s[0] is nil.
func testLengthBoundedLowBoundSlicingKeepsElementOffset() {
	s := make([]*int, 2)
	s[0] = nil
	s[1] = new(int)
	t := s[min(len(s), 1):]
	_ = *t[0]
}

func testOtherSlicingCreatesNonNilProducerForAnySlice() {
	var nilA, nonNilA []int = nil, []int{1}
	l, m, n := 1, 1, 1
	switch 0 {
	case 1:
		// [:n]
		b := nilA[:n] //want "sliced into"
		print(b[0])
		c := nonNilA[:n]
		print(c[0])
	case 2:
		// [0:n]
		b := nilA[0:n] //want "sliced into"
		print(b[0])
		c := nonNilA[0:n]
		print(c[0])
	case 3:
		// [m:n]
		b := nilA[m:n] //want "sliced into"
		print(b[0])
		c := nonNilA[m:n]
		print(c[0])
	case 4:
		// [0:n:0]
		b := nilA[0:n:0] //want "sliced into"
		print(b[0])
		c := nonNilA[0:n:0]
		print(c[0])
	case 5:
		// [0:m:n]
		b := nilA[0:m:n] //want "sliced into"
		print(b[0])
		c := nonNilA[0:m:n]
		print(c[0])
	case 6:
		// [m:n:0]
		b := nilA[m:n:0] //want "sliced into"
		print(b[0])
		c := nonNilA[m:n:0]
		print(c[0])
	case 7:
		// [l:m:n]
		b := nilA[l:m:n] //want "sliced into"
		print(b[0])
		c := nonNilA[l:m:n]
		print(c[0])
	}
}

func testOtherInterestingCasesOnZeroSlicing() {
	var twoDSlice [][]int
	switch 0 {
	case 1:
		// cascaded slice expressions
		c := twoDSlice[:0]
		d := c[:]
		e := d[0:0]
		f := e[0:]
		print(f[0]) //want "sliced into"
	case 2:
		// nested slice expressions
		c := twoDSlice[:0][:0]
		print(c[0]) //want "sliced into"

		c = twoDSlice[:0][0:]
		print(c[0]) //want "sliced into"

		c = twoDSlice[:0][1:3] //want "sliced into"
		print(c[1])

		c = twoDSlice[0:][:0]
		print(c[1]) //want "sliced into"

		c = twoDSlice[0:][0:]
		print(c[1]) //want "sliced into"

		c = twoDSlice[:0][1:3] //want "sliced into"
		print(c[1])

		c = twoDSlice[1:3][:0] //want "sliced into"
		print(c[1])            //want "sliced into"

		c = twoDSlice[1:3][0:] //want "sliced into"
		print(c[1])

		c = twoDSlice[1:3][1:3] //want "sliced into"
		print(c[1])
	}
}

func testInterProcedural() {
	var nilA, nonNilA []int = nil, []int{1}
	switch 0 {
	case 1:
		// use slicing as parameter

		// We make several copies of the same function as we want to make sure nilaway reports an
		// error for each call.

		// zero slicing triggering nil producer all the time, e.g., [:0]
		helperSliceParamForNilableParam1(nilA[:0])
		helperSliceParamForNilableParam2(nonNilA[:0])

		// zero slicing that preserves nilability of original slice, e.g., [0:]
		helperSliceParamForNilableParam3(nilA[0:])
		helperSliceParamForNonNilParam(nonNilA[0:])

		// non-zero slicing triggering non-nil producer all the time, e.g, [1:3]
		helperSliceParamForNonNilParam(nilA[1:3]) //want "sliced into"
		helperSliceParamForNonNilParam(nonNilA[1:3])
	case 2:
		// use slicing as return result

		// zero slicing triggering nil producer all the time, e.g., [:0]
		b := helperReturnZeroSlicingAlwaysNilProducerForNilableParam(nilA)
		print(b[1]) //want "sliced into"
		c := helperReturnZeroSlicingAlwaysNilProducerForNonNilParam(nonNilA)
		print(c[1]) //want "sliced into"

		// zero slicing that preserves nilability of original slice, e.g., [0:]
		b = helperReturnZeroSlicingPreserveForNilableParam(nilA)
		print(b[1]) //want "sliced into"
		c = helperReturnZeroSlicingPreserveForNonNilParam(nonNilA)
		print(c[1])

		// non-zero slicing triggering non-nil producer all the time, e.g, [1:3]
		b = helperReturnNonZeroSlicingNonNilProducerForNilableParam(nilA)
		print(b[1])
		c = helperReturnNonZeroSlicingNonNilProducerForNonNilParam(nonNilA)
		print(c[1])
	}
}

func helperSliceParamForNilableParam1(b []int) {
	print(b[0]) //want "sliced into"
}

func helperSliceParamForNilableParam2(b []int) {
	print(b[0]) //want "sliced into"
}

func helperSliceParamForNilableParam3(b []int) {
	print(b[0]) //want "sliced into"
}

// Must annotate because the default nilability of a slice type is nilable; see
// `annotation.TypeIsDefaultNilable`. Same for a few helper functions following.
// nonnil(b)
func helperSliceParamForNonNilParam(b []int) {
	print(b[0])
}

func helperReturnZeroSlicingAlwaysNilProducerForNilableParam(b []int) []int {
	return b[:0]
}

// nonnil(b)
func helperReturnZeroSlicingAlwaysNilProducerForNonNilParam(b []int) []int {
	return b[:0]
}

func helperReturnZeroSlicingPreserveForNilableParam(b []int) []int {
	return b[0:]
}

// nonnil(b, result 0)
func helperReturnZeroSlicingPreserveForNonNilParam(b []int) []int {
	return b[0:]
}

// nonnil(result 0)
func helperReturnNonZeroSlicingNonNilProducerForNilableParam(b []int) []int {
	return b[1:3] //want "sliced into"
}

// nonnil(b, result 0)
func helperReturnNonZeroSlicingNonNilProducerForNonNilParam(b []int) []int {
	return b[1:3]
}

// TODO: Uncomment this test after we finish
/* func testSlicingTrackSliceExprAsWhole(c int) {
	var b []int
	if b[:] != nil { // direct pass the trackable expression can only handle if b != nil
		a := b[:]
		c = a[1] // OK!
	}
} */

func testSliceAssignNil(a []*int) {
	a[0] = nil
	print(*a[0]) //want "dereferenced"
}

func testAppendNil() {
	// Now, we append a literal nil into a deeply nonnil slice.
	a := []*int{new(int)}
	a = append(a, nil)
	_ = a[len(a)-1] //want "sliced into"
}

type namedPtrSlice []*int

// Named slice types (and aliases) must get the same append handling as plain slices.
func testAppendNilNamedSlice() {
	a := namedPtrSlice{new(int)}
	a = append(a, nil)
	_ = a[len(a)-1] //want "sliced into"
}

func testAppend() {
	var c *int
	b := c
	a := []*int{new(int)}
	a = append(a, b)
	print(*a[len(a)-1]) //want "sliced into"
	c = nil
	a = []*int{new(int)}
	a = append(a, c)
	print(*a[len(a)-1]) //want "sliced into"
}

func nilableFun() *int {
	return nil
}

func nilableFun2() *int {
	return nil
}

func testAppendNilableFunc(a []*int) {
	a[0] = nilableFun()
	print(*a[0]) //want "dereferenced"
	a = []*int{new(int)}
	a = append(a, nilableFun2())
	print(*a[len(a)-1]) //want "sliced into"
}

// nonnil(a, a[])
// nilable(b, b[])
func testTheFirstArgumentOfAppend(a, b []*int) {
	t := 1
	a = append(b, &t) // TODO: this will be handled once we fix
	print(*a[0])
}

func testVariadicArgs() {
	b := make([]*int, 1)
	b[0] = nil
	print(*b[0]) //want "dereferenced"
	a := []*int{new(int)}
	a = append(a, b...)
	b = append(b, a...)
}

// nonnil(a, a[], nonnilvar)
// nilable(nilablevar)
func testMultipleAppendArgs(a []*int, nilablevar, nonnilvar *int) {
	a = append(a, nonnilvar, nilablevar, nil) // TODO: this will be handled once we fix
}

func testAppendNilableForLocalVar() {
	var a = make([]*int, 0)
	a = append(a, nil)
	print(*a[0]) //want "literal `nil` sliced into"
}

var a = make([]*int, 0)

func testAppendNilableForGlobalVar() {
	a = append(a, nil)
	print(*a[0]) //want "literal `nil` sliced into"

	a = nil
	print(*a[0]) //want "literal `nil` sliced into"
}

// Test that writing to an index of a slice is safe after an element has been appended to it, even if
// that element is nil (see issue #356).
func testWriteAfterAppendNil(s []*int) {
	s = append(s, nil)
	s[len(s)-1] = new(int)
}

// Test that nil elements that may be left in the slice are still reported.
func testReadAfterAppendNilAndWrite(n int) {
	s := []*int{new(int)}

	switch 0 {
	case 1:
		// Another element is overwritten.
		s = append(s, nil)
		s[0] = new(int)
		print(*s[len(s)-1]) //want "sliced into"
	case 2:
		// The nil element is overwritten in one branch only.
		s = append(s, nil)
		if aBool {
			s[len(s)-1] = new(int)
		}
		print(*s[len(s)-1]) //want "sliced into"
	case 3:
		for i := 0; i < n; i++ {
			s = append(s, nil)
			s[0] = new(int)
		}
		print(*s[n]) //want "sliced into"
	case 4:
		// Another slice is overwritten.
		t := []*int{new(int)}
		s = append(s, nil)
		t = append(t, nil)
		t[len(t)-1] = new(int)
		print(*s[len(s)-1]) //want "sliced into"
	case 5:
		// The nil element is read through an alias.
		s = append(s, nil)
		alias := s
		s[0] = new(int)
		print(*alias[len(alias)-1]) //want "sliced into"
	case 6:
		// The write itself reads the nil element.
		m := make([]*int, 1)
		s = append(s, nil)
		m[*s[len(s)-1]] = new(int) //want "sliced into"
	case 7:
		// Writing to an element of an element reads the outer slice.
		var inner []*int
		outer := append([][]*int{}, inner)
		outer[0][0] = new(int) //want "sliced into"
	}
}

// Test that writes to slices that may be nil are still reported.
func testWriteToNilSliceWithAppend() {
	switch 0 {
	case 1:
		// The slice is only appended to after the write.
		var s []*int
		s[0] = new(int) //want "sliced into"
		s = append(s, nil)
	case 2:
		// The slice is only appended to in one branch.
		var s []*int
		if aBool {
			s = append(s, nil)
		}
		s[0] = new(int) //want "unassigned variable `s` sliced into"
	case 3:
		// Appending all elements of an empty slice to a nil slice gives a nil slice.
		var s, empty []*int
		s = append(s, empty...)
		s[0] = new(int) //want "sliced into"
	case 4:
		// Only the builtin append is known to return a nonnil slice.
		s := []*int{new(int)}
		s = notAppend(s, new(int))
		s[0] = new(int) //want "sliced into"
	}
}

func notAppend([]*int, *int) []*int {
	return nil
}

func testShadowAppend() {
	// Shadow the builtin append function that returns the same slice without modifications.
	var append = func(s []*int, x ...*int) []*int { return s }
	a = append(a, nil) // Safe here because the shadowed append does not touch the elements.
}

// Test that a length check through a local variable holding the result of `len(a)` is treated
// the same as checking `len(a)` directly (see issue #94).
func lengthCheckViaLocalVarTest(mp map[string][]*int) *int {
	var a []int

	switch 0 {
	case 1:
		n := len(a)
		if n == 0 {
			return nil
		}
		_ = a[0]
	case 2:
		n := len(a)
		if n > 0 {
			_ = a[0]
		}
	case 3:
		n := len(a)
		if 0 != n {
			_ = a[0]
		}
	case 4:
		var n = len(a)
		if n >= 1 {
			_ = a[0]
		}
	case 5:
		if n := len(a); n != 0 {
			_ = a[0]
		}
	case 6:
		if !(len(a) == 0) {
			_ = a[0]
		}
	case 7:
		n := len(a)
		if !(n == 0) {
			_ = a[0]
		}
	case 8:
		// `i >= 0` with `i := len(a) - 1` implies `len(a) >= 1`.
		if i := len(a) - 1; i >= 0 {
			_ = a[i]
		}
	case 9:
		// The example from issue #94.
		sl := mp["foo"]
		slLen := len(sl)
		if slLen == 0 {
			return nil
		}
		return sl[0]
	case 10:
		n := len(a)
		if n == 0 {
			_ = a[0] //want "sliced into"
		}
	case 11:
		n := len(a)
		if n >= 0 {
			_ = a[0] //want "sliced into"
		}
	case 12:
		// `n` is reassigned, so it no longer reflects `len(a)`.
		n := len(a)
		n = 1
		if n > 0 {
			_ = a[0] //want "sliced into"
		}
	case 13:
		// `n` is incremented, so it no longer reflects `len(a)`.
		n := len(a)
		n++
		if n > 0 {
			_ = a[0] //want "sliced into"
		}
	case 14:
		// `a` is reassigned after its length was taken.
		n := len(a)
		a = nil
		if n > 0 {
			_ = a[0] //want "sliced into"
		}
	case 15:
		// `n` may or may not hold `len(a)` depending on the path taken.
		n := len(a)
		if mp == nil {
			n = 1
		}
		if n > 0 {
			_ = a[0] //want "sliced into"
		}
	case 16:
		// `i >= 0` with `i := len(a) + 1` tells us nothing.
		if i := len(a) + 1; i >= 0 {
			_ = a[0] //want "sliced into"
		}
	case 17:
		// `n` holds `len(b)` on one path but `len(a)` on the other.
		var b []int
		n := len(a)
		if mp == nil {
			n = len(b)
		}
		if n > 0 {
			_ = b[0] //want "sliced into"
		}
	case 18:
		// `n` holds `len(a)` or `len(b)` depending on the branch taken.
		var b []int
		var n int
		if mp == nil {
			n = len(a)
		} else {
			n = len(b)
		}
		if n > 0 {
			_ = a[0] //want "sliced into"
			_ = b[0] //want "sliced into"
		}
	case 19:
		// `n` is not the length of `a` itself, so `n > 0` tells us nothing about `a`.
		n := max(len(a), 1)
		if n > 0 {
			_ = a[0] //want "sliced into"
		}
	case 20:
		// `n` is not the length of `a` itself, so `n > 0` tells us nothing about `a`.
		n := lenLocalVarOffset(len(a))
		if n > 0 {
			_ = a[0] //want "sliced into"
		}
	case 21:
		// A field can be modified by a call, so it is not tracked.
		h := &lenLocalVarHolder{}
		h.n = len(a)
		h.reset()
		if h.n > 0 {
			_ = a[0] //want "sliced into"
		}
	case 22:
		// A global variable can be modified by a call, so it is not tracked.
		lenLocalVarGlobal = len(a)
		lenLocalVarResetGlobal()
		if lenLocalVarGlobal > 0 {
			_ = a[0] //want "sliced into"
		}
	case 23:
		// `n` holds `len(a)` on every path into the conditional.
		n := len(a)
		if mp == nil {
			dummyConsume(nil)
		}
		if n > 0 {
			_ = a[0]
		}
	case 24:
		// `n > 0` with `n := len(a) + 1` holds even when `a` is nil.
		n := len(a) + 1
		if n > 0 {
			_ = a[0] //want "sliced into"
		}
	case 25:
		// `len(a) - -1` is `len(a) + 1`.
		n := len(a) - -1
		if n > 0 {
			_ = a[0] //want "sliced into"
		}
	case 26:
		n := len(a) + 1
		if n >= 1 {
			_ = a[0] //want "sliced into"
		}
	case 27:
		n := len(a) + 1
		if n == 1 {
			_ = a[0] //want "sliced into"
		}
	case 28:
		// `n > 0` with `n := len(a) - 1` implies `len(a) > 1`.
		n := len(a) - 1
		if n > 0 {
			_ = a[0]
		}
	case 29:
		// A zero offset is the same as no offset.
		n := len(a) + 0
		if n > 0 {
			_ = a[0]
		}
	case 30:
		// `len(a) + -1` is `len(a) - 1`.
		n := len(a) + -1
		if n >= 0 {
			_ = a[0]
		}
	case 31:
		// `n` is reassigned on one path, but to the same length expression.
		n := len(a)
		if mp == nil {
			n = len(a)
		}
		if n > 0 {
			_ = a[0]
		}
	case 32:
		// `n` is assigned the same length expression on both branches.
		var n int
		if mp == nil {
			n = len(a)
		} else {
			n = len(a)
		}
		if n > 0 {
			_ = a[0]
		}
	case 33:
		// `n` is reassigned on one path to a different offset of the same length.
		n := len(a)
		if mp == nil {
			n = len(a) - 1
		}
		if n >= 0 {
			_ = a[0] //want "sliced into"
		}
	case 34:
		// A field can be modified by a call, so its length is not tracked.
		h := &lenLocalVarSliceHolder{s: []int{1}}
		n := len(h.s)
		h.clear()
		if n > 0 {
			_ = h.s[0] //want "sliced into"
		}
	case 35:
		// A map entry can be modified by a call, so it is not tracked.
		n := len(mp["foo"])
		lenLocalVarClearMapEntry(mp)
		if n > 0 {
			_ = mp["foo"][0] //want "sliced into"
		}
	case 36:
		// `b` is captured by a function literal that can modify it.
		var b []int
		n := len(b)
		clearB := func() { b = nil }
		clearB()
		if n > 0 {
			_ = b[0] //want "sliced into"
		}
	case 37:
		// `n` is captured by a function literal that can modify it.
		var b []int
		n := len(b)
		bump := func() { n = 1 }
		bump()
		if n > 0 {
			_ = b[0] //want "sliced into"
		}
	case 38:
		// `b` is captured by a function literal, so it is not tracked even though the literal
		// only reads it.
		var b []int
		n := len(b)
		_ = func() int { return len(b) }
		if n > 0 {
			_ = b[0] //want "sliced into"
		}
	case 39:
		// The address of `b` is taken, so it can be modified by a call.
		var b []int
		n := len(b)
		lenLocalVarClearSlice(&b)
		if n > 0 {
			_ = b[0] //want "sliced into"
		}
	case 40:
		// The address of `n` is taken, so it can be modified by a call.
		var b []int
		n := len(b)
		lenLocalVarSetInt(&n)
		if n > 0 {
			_ = b[0] //want "sliced into"
		}
	case 41:
		// A pointer receiver method takes the address of `s` implicitly.
		var s lenLocalVarSlice
		n := len(s)
		s.clear()
		if n > 0 {
			_ = s[0] //want "sliced into"
		}
	case 42:
		// A value receiver method cannot modify `s`.
		var s lenLocalVarSlice
		n := len(s)
		s.first()
		if n > 0 {
			_ = s[0]
		}
	case 43:
		// A copy of `a` can be modified without affecting `a`.
		b := a
		n := len(a)
		b = nil
		_ = b
		if n > 0 {
			_ = a[0]
		}
	}
	return nil
}

var lenLocalVarGlobalSlice = []int{1, 2, 3, 4, 5}

func lenLocalVarClearGlobalSlice() { lenLocalVarGlobalSlice = nil }

// A package-level variable can be modified by a call, so its length is not tracked.
func lengthCheckViaLocalVarGlobalSliceTest() {
	n := len(lenLocalVarGlobalSlice)
	lenLocalVarClearGlobalSlice()
	if n > 0 {
		_ = lenLocalVarGlobalSlice[0] //want "sliced into"
	}
}

// A parameter is a local copy that the caller cannot modify, so its length is tracked.
//
// nilable(a)
func lengthCheckViaLocalVarParamTest(a []int) {
	n := len(a)
	dummyConsume(nil)
	if n > 0 {
		_ = a[0]
	}
}

// `len` of a pointer to an array does not evaluate the pointer, so `n > 0` does not make `p` non-nil.
func lengthCheckViaLocalVarArrayPtrTest() int {
	var p *[1]int
	n := len(p)
	if n > 0 {
		return p[0] //want "unassigned variable `p` dereferenced"
	}
	return 0
}

func lenLocalVarOffset(n int) int { return n + 1 }

type lenLocalVarHolder struct{ n int }

func (h *lenLocalVarHolder) reset() { h.n = 1 }

var lenLocalVarGlobal int

func lenLocalVarResetGlobal() { lenLocalVarGlobal = 1 }

// nilable(s)
type lenLocalVarSliceHolder struct{ s []int }

func (h *lenLocalVarSliceHolder) clear() { h.s = nil }

func lenLocalVarClearMapEntry(mp map[string][]*int) { mp["foo"] = nil }

func lenLocalVarClearSlice(p *[]int) { *p = nil }

func lenLocalVarSetInt(p *int) { *p = 1 }

type lenLocalVarSlice []int

func (s *lenLocalVarSlice) clear() {
	if s != nil {
		*s = nil
	}
}

func (s lenLocalVarSlice) first() int {
	if len(s) == 0 {
		return 0
	}
	return s[0]
}

// Test that writes to a nil element are still reported if the append was to another slice, which the
// result of a call may hide (e.g., `append(outer, inner)[0]` need not be `inner`).
func testWriteToNilElementWithAppend() {
	inner := [][]*int{nil}

	switch 0 {
	case 1:
		var outer [][][]*int
		append(outer, inner)[0] = append([][]*int{}, nil)
		inner[0][0] = new(int) //want "sliced into"
	case 2:
		(append([][]*int{nil}, inner...))[:][0] = append([]*int{}, nil)
		inner[0][0] = new(int) //want "sliced into"
	case 3:
		newNilElement()[0] = append([]*int{}, nil)
		newNilElement()[0][0] = new(int) //want "sliced into"
	case 4:
		inner[0] = append(inner[0], nil)
		append([][]*int{nil}, inner...)[0][0] = new(int) //want "sliced into"
	case 5:
		inner[0] = append(inner[0], nil)
		inner = append([][]*int{nil}, inner...)
		inner[0][0] = new(int) //want "sliced into"
	case 6:
		inner[0] = append(inner[0], nil)
		first := append([][]*int{nil}, inner...)[0]
		first[0] = new(int) //want "sliced into"
	case 7:
		// The slice is a different one in one branch only.
		inner[0] = append(inner[0], nil)
		maybeInner := inner
		if aBool {
			maybeInner = append([][]*int{nil}, inner...)
		}
		maybeInner[0][0] = new(int) //want "sliced into"
	case 8:
		elems := []any{0}
		elems[0] = append([]*int{}, nil)
		switch elem := append([]any{[]*int(nil)}, elems...)[0].(type) {
		case []*int:
			elem[0] = new(int) //want "sliced into"
		}
	}
}

func newNilElement() [][]*int {
	return [][]*int{nil}
}

// Test that writes are still reported if the index in the path of the slice may have changed since the
// append.
func testWriteAfterAppendNilWithChangedIndex(n int) {
	s := [][]*int{nil, nil}
	i := 0

	switch 0 {
	case 1:
		s[i] = append(s[i], nil)
		i = 1
		s[i][0] = new(int) //want "sliced into"
	case 2:
		s[i] = append(s[i], nil)
		i++
		s[i][0] = new(int) //want "sliced into"
	case 3:
		for ; i < n; i++ {
			if i == 0 {
				s[i] = append(s[i], nil)
			} else {
				s[i][0] = new(int) //want "sliced into"
			}
		}
	case 4:
		index := struct{ i int }{}
		s[index.i] = append(s[index.i], nil)
		index.i = 1
		s[index.i][0] = new(int) //want "sliced into"
	case 5:
		var keys []int
		s[len(keys)] = append(s[len(keys)], nil)
		keys = append(keys, n)
		s[len(keys)][0] = new(int) //want "sliced into"
	case 6:
		m := map[string][]*int{}
		key := "a"
		m[key] = append(m[key], nil)
		key = "b"
		m[key][0] = new(int) //want "sliced into"
	case 7:
		// The slice is appended to before it is stored.
		elem := append([]*int{}, nil)
		s[i] = elem
		i = 1
		s[i][0] = new(int) //want "sliced into"
	case 8:
		// The slice is stored in another variable before the write.
		s[i] = append(s[i], nil)
		i = 1
		elem := s[i]
		elem[0] = new(int) //want "sliced into"
	case 9:
		// Constants of the same name are different indexes.
		{
			const row = 0
			s[row] = append(s[row], nil)
		}
		{
			const row = 1
			s[row][0] = new(int) //want "sliced into"
		}
	}
}

// Test that writes in a loop are still reported if the slice is only appended to after them.
func testWriteBeforeAppendNilInLoop(all []struct{ s []*int }) {
	var local struct{ s []*int }
	for range all {
		local.s[0] = new(int) //want "sliced into"
		local.s = append(local.s, nil)
	}
	for _, elem := range all {
		elem.s[0] = new(int) //want "sliced into"
		elem.s = append(elem.s, nil)
	}
}

// Test that writing to an index of an element or a field is safe after appending to it.
func testWriteAfterAppendNilToElement(s [][]*int, m map[string][]*int, t struct{ s []*int }) {
	if len(s) == 0 {
		return
	}
	s[0] = append(s[0], nil)
	s[0][len(s[0])-1] = new(int)

	m["a"] = append(m["a"], nil)
	m["a"][len(m["a"])-1] = new(int)

	t.s = append(t.s, nil)
	t.s[len(t.s)-1] = new(int)
}
