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

package namedreturn

import "errors"

// When a deferred function recovers from a panic, the function returns the current values of its
// named results. The callers are declared before the producers (see the NOTE on testNamedReturns).
func testRecover(fail bool) {
	p1, _ := recoverSetsErr(fail)
	print(*p1) //want "result 0 of `recoverSetsErr.*` lacking guarding"

	if p, err := recoverSetsErr(fail); err == nil {
		print(*p)
	}
	if p, err := recoverIgnoresErr(fail); err == nil {
		print(*p) //want "returned from `recoverIgnoresErr.*` via named return `p`"
	}

	print(*recoverSingleResult(fail)) //want "returned from `recoverSingleResult.*` via named return `p`"
	print(*recoverBare(fail))         //want "returned from `recoverBare.*` via named return `p`"
	print(*recoverSetsResult(fail))
	print(*recoverAfterAssignment(fail))
	print(*recoverNilParam(new(int), fail)) //want "returned from `recoverNilParam.*` via named return `p`"

	if p, err := recoverAssignedToVar(fail); err == nil {
		print(*p)
	}
	if p, err := recoverEarlyReturn(fail); err == nil {
		print(*p)
	}
	p2, _ := recoverEarlyReturn(fail)
	print(*p2) //want "result 0 of `recoverEarlyReturn.*` lacking guarding"
}

func recoverSetsErr(fail bool) (p *int, err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("failed")
		}
	}()
	if fail {
		panic("failed")
	}
	return new(int), nil
}

func recoverIgnoresErr(fail bool) (p *int, err error) {
	defer func() {
		if r := recover(); r != nil {
			print("recovered")
		}
	}()
	if fail {
		panic("failed")
	}
	return new(int), nil
}

func recoverSingleResult(fail bool) (p *int) {
	defer func() {
		if r := recover(); r != nil {
			print("recovered")
		}
	}()
	if fail {
		panic("failed")
	}
	return new(int)
}

func recoverBare(fail bool) (p *int) {
	defer func() { recover() }()
	if fail {
		panic("failed")
	}
	return new(int)
}

func recoverSetsResult(fail bool) (p *int) {
	defer func() {
		if recover() != nil {
			p = new(int)
		}
	}()
	if fail {
		panic("failed")
	}
	return new(int)
}

func recoverAfterAssignment(fail bool) (p *int) {
	defer func() { recover() }()
	p = new(int)
	if fail {
		panic("failed")
	}
	return p
}

func recoverNilParam(x *int, fail bool) (p *int) {
	defer func() { recover() }()
	if fail {
		panic("failed")
	}
	return x
}

func recoverAssignedToVar(fail bool) (p *int, err error) {
	defer func() {
		r := recover()
		if nil != r {
			err = errors.New("failed")
		}
	}()
	if fail {
		panic("failed")
	}
	return new(int), nil
}

func recoverEarlyReturn(fail bool) (p *int, err error) {
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		err = errors.New("failed")
	}()
	if fail {
		panic("failed")
	}
	return new(int), nil
}

// The panics below do not return to the caller, or do so in a way that we do not model.
func testNoRecover(fail bool) {
	print(*noRecover(fail))
	print(*recoverAfterPanic(fail))
	print(*recoverConditionalDefer(fail))
	print(*recoverNested(fail))
	print(*recoverRepanics(fail))
	if p, err := recoverConditional(fail); err == nil {
		print(*p)
	}
	if p, err := recoverTypeSwitch(fail); err == nil {
		print(*p)
	}
	if p, err := recoverErrorOnly(fail); err == nil {
		print(*p)
	}
	print(*recoverComparesValue(fail))
	print(*recoverChecksOtherVar(fail))
	print(*recoverPanicsInLiteral(fail))
	print(*recoverPanicsInAssignment(fail))
	print(*recoverShortCircuit(fail))
	print(*recoverReassigned(fail))
	print(*recoverInGoroutine(fail))
	print(*recoverNestedDefer(fail))
	print(*recoverTwice(fail))
	print(*recoverOtherDeferSetsResult(fail))
	print(*recoverShadowed(fail))
	print(*recoverShadowedNil(fail))
	print(*recoverInLoop(fail))
	print(*recoverOtherDeferPanics(fail))
	print(*recoverOtherDeferSetsAlias(fail))
}

func noRecover(fail bool) (p *int) {
	defer func() { print("done") }()
	if fail {
		panic("failed")
	}
	return new(int)
}

func recoverAfterPanic(fail bool) (p *int) {
	if fail {
		panic("failed")
	}
	defer func() { recover() }()
	return new(int)
}

func recoverConditionalDefer(fail bool) (p *int) {
	if !fail {
		defer func() { recover() }()
	}
	if fail {
		panic("failed")
	}
	return new(int)
}

// recover has no effect when it is not called directly by the deferred function.
func recoverNested(fail bool) (p *int) {
	defer func() {
		func() { recover() }()
	}()
	if fail {
		panic("failed")
	}
	return new(int)
}

func recoverRepanics(fail bool) (p *int) {
	defer func() {
		if r := recover(); r != nil {
			panic(r)
		}
	}()
	if fail {
		panic("failed")
	}
	return new(int)
}

func recoverConditional(fail bool) (p *int, err error) {
	defer func() {
		if dummy && recover() != nil {
			err = errors.New("failed")
		}
	}()
	if fail {
		panic("failed")
	}
	return new(int), nil
}

// The function literals below branch on a condition that we cannot evaluate.
func recoverTypeSwitch(fail bool) (p *int, err error) {
	defer func() {
		switch r := recover().(type) {
		case nil:
		case error:
			err = &myErr{}
		default:
			panic(r)
		}
	}()
	if fail {
		panic("failed")
	}
	return new(int), nil
}

func recoverErrorOnly(fail bool) (p *int, err error) {
	defer func() {
		if _, ok := recover().(error); ok {
			err = errors.New("failed")
		}
	}()
	if fail {
		panic("failed")
	}
	return new(int), nil
}

func recoverComparesValue(fail bool) (p *int) {
	defer func() {
		if recover() != "failed" {
			p = nil
		}
	}()
	p = new(int)
	if fail {
		panic("failed")
	}
	return p
}

func recoverChecksOtherVar(fail bool) (p *int) {
	var err error
	defer func() {
		if r := recover(); err != nil {
			print(r)
			p = nil
		}
	}()
	p = new(int)
	if fail {
		panic("failed")
	}
	return p
}

func recoverPanicsInLiteral(fail bool) (p *int) {
	defer func() {
		if r := recover(); r != nil {
			_ = func() int { panic(r) }()
		}
	}()
	if fail {
		panic("failed")
	}
	return new(int)
}

func alwaysPanics() int { panic("failed") }

func recoverPanicsInAssignment(fail bool) (p *int) {
	defer func() {
		if recover() != nil {
			_ = alwaysPanics()
		}
	}()
	if fail {
		panic("failed")
	}
	return new(int)
}

func recoverShortCircuit(fail bool) (p *int) {
	defer func() {
		recovered := dummy && recover() != nil
		if recovered {
			p = new(int)
		}
	}()
	if fail {
		panic("failed")
	}
	return new(int)
}

func recoverReassigned(fail bool) (p *int) {
	defer func() {
		r := recover()
		r = nil
		if r == nil {
			p = new(int)
		}
	}()
	if fail {
		panic("failed")
	}
	return new(int)
}

// The call in the new goroutine does not recover from this panic.
func recoverInGoroutine(fail bool) (p *int) {
	defer func() { go recover() }()
	if fail {
		panic("failed")
	}
	return new(int)
}

func recoverNestedDefer(fail bool) (p *int) {
	defer func() {
		defer func() { p = new(int) }()
		recover()
	}()
	if fail {
		panic("failed")
	}
	return new(int)
}

// The second call returns nil, since the first one already recovered from the panic.
func recoverTwice(fail bool) (p *int) {
	defer func() {
		recover()
		if recover() == nil {
			p = new(int)
		}
	}()
	if fail {
		panic("failed")
	}
	return new(int)
}

func recoverOtherDeferSetsResult(fail bool) (p *int) {
	defer func() {
		if p == nil {
			p = new(int)
		}
	}()
	defer func() { recover() }()
	if fail {
		panic("failed")
	}
	return new(int)
}

func recoverShadowed(fail bool) (p *int) {
	recover := func() any { return nil }
	defer func() { recover() }()
	if fail {
		panic("failed")
	}
	return new(int)
}

func recoverShadowedNil(fail bool) (p *int) {
	nil := any("failed")
	defer func() {
		if recover() == nil {
			p = new(int)
		}
	}()
	if fail {
		panic("failed")
	}
	return new(int)
}

// The second deferred call sets the result, since the first one already recovered from the panic.
func recoverInLoop(fail bool) (p *int) {
	for range 2 {
		defer func() {
			if recover() == nil {
				p = new(int)
			}
		}()
	}
	if fail {
		panic("failed")
	}
	return new(int)
}

func recoverOtherDeferPanics(fail bool) (p *int) {
	defer func() { panic("failed") }()
	defer func() { recover() }()
	if fail {
		panic("failed")
	}
	return new(int)
}

func recoverOtherDeferSetsAlias(fail bool) (p *int) {
	ptr := &p
	defer func() { *ptr = new(int) }()
	defer func() { recover() }()
	if fail {
		panic("failed")
	}
	return new(int)
}
