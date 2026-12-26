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

package slices

// Slicing a nil slice is safe when every index is zero. The functions below slice a possibly nil
// slice inside a branch whose condition bounds the index by len or cap of that slice, so a nil
// slice forces the index to zero and no diagnostic is expected. The functions at the end are
// negative controls that must still be reported.

func boundGuardCap(n int) []int {
	var z []int
	if n >= 0 && n <= cap(z) {
		return z[:n]
	}
	return nil
}

func boundGuardLenOfOther(other []int) []int {
	var s []int
	if len(s) >= len(other) {
		return s[:len(other)]
	}
	return nil
}

func boundGuardLen(n int) []int {
	var z []int
	if n <= len(z) {
		return z[:n]
	}
	return nil
}

func boundGuardStrict(n int) []int {
	var z []int
	if n < len(z) {
		return z[:n]
	}
	return nil
}

func boundGuardConverse(n int) []int {
	var z []int
	if cap(z) >= n {
		return z[:n]
	}
	return nil
}

func boundGuardEqual(n int) []int {
	var z []int
	if n == len(z) {
		return z[:n]
	}
	return nil
}

func boundGuardElseBranch(n int) []int {
	var z []int
	if n > len(z) {
		return nil
	}
	return z[:n]
}

func boundGuardNegated(n int) []int {
	var z []int
	if !(n > cap(z)) {
		return z[:n]
	}
	return nil
}

func boundGuardThreeIndex(n int) []int {
	var z []int
	if n <= cap(z) {
		return z[0:n:n]
	}
	return nil
}

func boundGuardMixedIndices(n int) []int {
	var z []int
	if n <= cap(z) {
		return z[:len(z):n]
	}
	return nil
}

func boundGuardThroughAssignment(n int) []int {
	var z []int
	if n <= cap(z) {
		y := z
		return y[:n]
	}
	return nil
}

func boundGuardTypeParamLength[S ~[]int | ~string](other S) []int {
	var z []int
	if len(other) <= cap(z) {
		return z[:len(other)]
	}
	return nil
}

func boundGuardGotoInFuncLit(n int) []int {
	var z []int
	retry := func(i int) int {
	L:
		if i < 3 {
			i++
			goto L
		}
		return i
	}
	if n <= cap(z) {
		_ = retry(n)
		return z[:n]
	}
	return nil
}

func boundGuardWrongDirection(n int) []int {
	var z []int
	if n >= cap(z) {
		return z[:n] //want "sliced into"
	}
	return nil
}

func boundGuardOtherSlice(n int, y []int) []int {
	var z []int
	if n <= cap(y) {
		return z[:n] //want "sliced into"
	}
	return nil
}

func boundGuardOtherIndex(n, m int) []int {
	var z []int
	if n <= cap(z) {
		return z[:m] //want "sliced into"
	}
	return nil
}

func boundGuardOutsideBranch(n int) []int {
	var z []int
	if n <= cap(z) {
		_ = n
	}
	return z[:n] //want "sliced into"
}

func boundGuardReassignedBound(n int) []int {
	var z []int
	if n <= cap(z) {
		n = 5
		return z[:n] //want "sliced into"
	}
	return nil
}

func boundGuardAddressTaken(n int) []int {
	var z []int
	p := &n
	if n <= cap(z) {
		*p = 5
		return z[:n] //want "sliced into"
	}
	return nil
}

func boundGuardAppendedOther(other []int) []int {
	var s []int
	if len(s) >= len(other) {
		other = append(other, 1)
		return s[:len(other)] //want "sliced into"
	}
	return nil
}

func boundGuardNonzeroOffset(n int) []int {
	var z []int
	if n <= cap(z) {
		return z[1:n] //want "sliced into"
	}
	return nil
}

func boundGuardMapLength(m map[int]int) []int {
	var s []int
	if len(m) <= cap(s) {
		m[0] = 1
		return s[:len(m)] //want "sliced into"
	}
	return nil
}

func boundGuardChannelLength(ch chan int) []int {
	var s []int
	if len(ch) <= cap(s) {
		ch <- 1
		return s[:len(ch)] //want "sliced into"
	}
	return nil
}

func boundGuardTypeParamMapLength[M ~[]int | ~map[int]int](m M) []int {
	var s []int
	if len(m) <= cap(s) {
		return s[:len(m)] //want "sliced into"
	}
	return nil
}

func boundGuardGotoRedeclared(i int) []int {
	var z []int
L:
	n := 5 * i
	if n <= cap(z) {
		if i == 0 {
			i = 1
			goto L
		}
		return z[:n] //want "sliced into"
	}
	return nil
}

func boundGuardForRedeclared() []int {
	z := make([]int, 1)
	for i := 0; i < 2; i++ {
		n := i
		if i == 1 {
			return z[:n] //want "sliced into"
		}
		z = nil
		if n > cap(z) {
			return nil
		}
	}
	return nil
}

func boundGuardRangeRedeclared(xs []int) []int {
	z := make([]int, 1)
	for i := range xs {
		var n = i
		if i == 1 {
			return z[:n] //want "sliced into"
		}
		z = nil
		if n > cap(z) {
			return nil
		}
	}
	return nil
}

func boundGuardParamInLoop(xs []int, n int) []int {
	var z []int
	for range xs {
		if n <= cap(z) {
			return z[:n]
		}
	}
	return nil
}

func boundGuardLoopInFuncLit(n int) []int {
	var z []int
	m := n
	f := func() {
		for i := 0; i < 2; i++ {
			k := i
			_ = k
		}
	}
	f()
	if m <= cap(z) {
		return z[:m]
	}
	return nil
}

const boundGuardZero = 0

func boundGuardShadowedConst() []int {
	var s []int
	if boundGuardZero <= cap(s) {
		const boundGuardZero = 1
		return s[:boundGuardZero] //want "sliced into"
	}
	return nil
}

func boundGuardIndexedOperand(n int) []int {
	ss := make([][]int, 2)
	ss[1] = nil
	if n <= cap(ss[1]) {
		return ss[1][:n] //want "sliced into"
	}
	return nil
}

func boundGuardFieldOperand(h *lenLocalVarSliceHolder, n int) []int {
	if n <= cap(h.s) {
		return h.s[:n]
	}
	return nil
}
