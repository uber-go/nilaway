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

package maps

// Tests for intra-procedural equivalence between constant map keys and unchanged
// local variables initialized with compile-time constants (issue #343).

type myMapKey string

func (k *myMapKey) change() {
	*k = "b"
}

var pkgKey = "a"

func getDynamicKey() string {
	return "a"
}

func mutateStr(p *string) {
	*p = "b"
}

func pairStrInt() (string, int) {
	return "b", 1
}

func computeIfAbsent(mapping map[string]*int, key string) {
	value, present := mapping[key]
	if !present {
		value = new(int)
		mapping[key] = value
	}
}

// --- Positive cases (must NOT be flagged) ---

func mixedSetVarThenLit() {
	outMap := map[string]*int{}
	key := "a"

	value, present := outMap[key]
	if !present {
		value = new(int)
		outMap[key] = value
	}

	*(outMap["a"]) = 1
}

func mixedSetLitThenVar() {
	outMap := map[string]*int{}
	key := "a"

	value, present := outMap["a"]
	if !present {
		value = new(int)
		outMap["a"] = value
	}

	*(outMap[key]) = 1
}

func mixedSetConstThenLit() {
	outMap := map[string]*int{}
	const key = "a"

	value, present := outMap[key]
	if !present {
		value = new(int)
		outMap[key] = value
	}

	*(outMap["a"]) = 1
}

func mixedSetLitThenConst() {
	outMap := map[string]*int{}
	const key = "a"

	value, present := outMap["a"]
	if !present {
		value = new(int)
		outMap["a"] = value
	}

	*(outMap[key]) = 1
}

func mixedSetVarDecl() {
	outMap := map[string]*int{}
	var key = "a"

	outMap[key] = new(int)
	*(outMap["a"]) = 1
}

func mixedSetTwoVars() {
	outMap := map[string]*int{}
	k1 := "a"
	k2 := "a"

	outMap[k1] = new(int)
	*(outMap[k2]) = 1
}

func mixedSetIntKey() {
	outMap := map[int]*int{}
	key := 1

	outMap[key] = new(int)
	*(outMap[1]) = 1
}

func mixedSetRawAndInterpreted() {
	outMap := map[string]*int{}
	key := `a`

	outMap[key] = new(int)
	*(outMap["a"]) = 1
}

func mixedSetDirectWrite() {
	outMap := map[string]*int{}
	key := "a"

	outMap[key] = new(int)
	*(outMap["a"]) = 1
}

func mixedSetConstKeyInLoop() {
	outMap := map[string]*int{}
	key := "a"

	for range 2 {
		outMap[key] = new(int)
		*(outMap["a"]) = 1
	}
}

func mixedSetNamedStringType() {
	outMap := map[myMapKey]*int{}
	key := myMapKey("a")

	outMap[key] = new(int)
	*(outMap["a"]) = 1
}

func mixedSetNestedKeyExpr() {
	keys := map[string]string{"a": "x"}
	key := "a"
	outMap := map[string]*int{}

	if _, ok := outMap[keys[key]]; !ok {
		outMap[keys[key]] = new(int)
	}
	*(outMap[keys["a"]]) = 1
}

func mixedSetConcatKey() {
	outMap := map[string]*int{}
	key := "a"

	outMap[key+"b"] = new(int)
	*(outMap["a"+"b"]) = 1
}

func mixedSetEmptyString() {
	outMap := map[string]*int{}
	key := ""

	outMap[key] = new(int)
	*(outMap[""]) = 1
}

func mixedSetAliasType() {
	type strAlias = string
	outMap := map[string]*int{}
	var key strAlias = "a"

	outMap[key] = new(int)
	*(outMap["a"]) = 1
}

func mixedSetAnyMapVarAny() {
	outMap := map[any]*int{}
	var key any = "a"

	outMap[key] = new(int)
	*(outMap["a"]) = 1
}

func mixedSetLoopInitNoReassign() {
	outMap := map[string]*int{}
	for key := "a"; dummy; {
		outMap[key] = new(int)
		*(outMap["a"]) = 1
	}
}

func mixedSetMultiVarOnlyOneReassigned() {
	outMap := map[string]*int{}
	var a, b = "a", "b"

	outMap[a] = new(int)
	outMap[b] = new(int)
	b = "c"
	*(outMap["a"]) = 1
	*(outMap["b"]) = 1 //want "lacking guarding"
}

func setWithVariableNotFlagged() {
	outMap := map[string]*int{}
	key := "a"

	value, present := outMap[key]
	if !present {
		value = new(int)
		outMap[key] = value
	}

	*(outMap[key]) = 1
}

func setWithConstantNotFlagged() {
	outMap := map[string]*int{}

	value, present := outMap["a"]
	if !present {
		value = new(int)
		outMap["a"] = value
	}

	*(outMap["a"]) = 1
}

// --- Existing TP / out-of-scope cases (must STAY flagged) ---

func notSetFlagged() {
	outMap := map[string]*int{}
	*(outMap["b"]) = 1 //want "lacking guarding"
}

func setByMethodFlagged() {
	outMap := map[string]*int{}
	computeIfAbsent(outMap, "a")
	*(outMap["a"]) = 1 //want "lacking guarding"
}

func notSetByMethodFlagged() {
	outMap := map[string]*int{}
	computeIfAbsent(outMap, "a")
	*(outMap["b"]) = 1 //want "lacking guarding"
}

// --- Negative / soundness cases (must STAY flagged) ---

func mixedSetReassignedBetweenWriteAndRead() {
	outMap := map[string]*int{}
	key := "a"

	outMap[key] = new(int)
	key = "b"
	*(outMap["a"]) = 1 //want "lacking guarding"
}

func mixedSetReassignedBeforeReadReverse() {
	outMap := map[string]*int{}
	key := "a"

	outMap["a"] = new(int)
	key = "b"
	*(outMap[key]) = 1 //want "lacking guarding"
}

func mixedSetCheckAndSetReassigned() {
	outMap := map[string]*int{}
	key := "a"

	value, present := outMap[key]
	if !present {
		value = new(int)
		outMap[key] = value
	}
	key = "b"

	*(outMap["a"]) = 1 //want "lacking guarding"
}

func mixedSetCompoundReassigned() {
	outMap := map[string]*int{}
	key := "a"

	outMap[key] = new(int)
	key += "b"
	*(outMap["a"]) = 1 //want "lacking guarding"
}

func mixedSetShortRedeclared() {
	outMap := map[string]*int{}
	key := "a"

	outMap[key] = new(int)
	key, _ = pairStrInt()
	*(outMap["a"]) = 1 //want "lacking guarding"
}

func mixedSetShortDefineRedeclared() {
	outMap := map[string]*int{}
	key := "a"

	outMap[key] = new(int)
	key, n := pairStrInt()
	_ = n
	*(outMap["a"]) = 1 //want "lacking guarding"
}

func mixedSetIncDecReassigned() {
	outMap := map[int]*int{}
	key := 1

	outMap[key] = new(int)
	key++
	*(outMap[1]) = 1 //want "lacking guarding"
}

func mixedSetReassignedInBranch() {
	outMap := map[string]*int{}
	key := "a"

	if dummy {
		key = "b"
	}
	outMap[key] = new(int)
	*(outMap["a"]) = 1 //want "lacking guarding"
}

func mixedSetReassignedInBranchAfterWrite() {
	outMap := map[string]*int{}
	key := "a"

	outMap[key] = new(int)
	if dummy {
		key = "b"
	}
	*(outMap["a"]) = 1 //want "lacking guarding"
}

func mixedSetUninitBranchAssign() {
	outMap := map[string]*int{}
	var key string
	if dummy {
		key = "a"
	} else {
		key = "a"
	}
	outMap[key] = new(int)
	*(outMap["a"]) = 1 //want "lacking guarding"
}

func mixedSetReassignedInLoop() {
	outMap := map[string]*int{}
	key := "a"

	for range 2 {
		outMap[key] = new(int)
		*(outMap["a"]) = 1 //want "lacking guarding"
		key = "b"
	}
}

func mixedSetReassignedInLoopPost() {
	outMap := map[string]*int{}
	for key := "a"; dummy; key = "b" {
		outMap[key] = new(int)
		*(outMap["a"]) = 1 //want "lacking guarding"
	}
}

func mixedSetDeclaredInLoopBody() {
	outMap := map[string]*int{}
	for range 2 {
		key := "a"
		outMap[key] = new(int)
		*(outMap["a"]) = 1 //want "lacking guarding"
	}
}

func mixedSetRangeKey() {
	outMap := map[string]*int{}
	for _, key := range []string{"a", "b"} {
		outMap[key] = new(int)
		*(outMap["a"]) = 1 //want "lacking guarding"
	}
}

func mixedSetModifiedInClosure() {
	outMap := map[string]*int{}
	key := "a"

	f := func() {
		key = "b"
	}
	outMap[key] = new(int)
	f()
	*(outMap["a"]) = 1 //want "lacking guarding"
}

func mixedSetModifiedInDeferredClosure() {
	outMap := map[string]*int{}
	key := "a"

	defer func() {
		key = "b"
	}()
	outMap[key] = new(int)
	*(outMap["a"]) = 1 //want "lacking guarding"
}

func mixedSetIncInClosure() {
	outMap := map[int]*int{}
	key := 1

	f := func() {
		key++
	}
	outMap[key] = new(int)
	f()
	*(outMap[1]) = 1 //want "lacking guarding"
}

func mixedSetAddressTakenLocal() {
	outMap := map[string]*int{}
	key := "a"

	p := &key
	*p = "b"
	outMap[key] = new(int)
	*(outMap["a"]) = 1 //want "lacking guarding"
}

func mixedSetAddressTakenCall() {
	outMap := map[string]*int{}
	key := "a"

	mutateStr(&key)
	outMap[key] = new(int)
	*(outMap["a"]) = 1 //want "lacking guarding"
}

func mixedSetAddressTakenImplicitMethod() {
	outMap := map[myMapKey]*int{}
	key := myMapKey("a")

	outMap[key] = new(int)
	key.change()
	*(outMap["a"]) = 1 //want "lacking guarding"
}

func mixedSetParameter(key string) {
	outMap := map[string]*int{}
	outMap[key] = new(int)
	*(outMap["a"]) = 1 //want "lacking guarding"
}

func mixedSetNonConstRHS() {
	outMap := map[string]*int{}
	key := getDynamicKey()

	outMap[key] = new(int)
	*(outMap["a"]) = 1 //want "lacking guarding"
}

func mixedSetDifferentKey() {
	outMap := map[string]*int{}
	key := "a"

	outMap[key] = new(int)
	*(outMap["b"]) = 1 //want "lacking guarding"
}

func mixedSetShadowedVar() {
	outMap := map[string]*int{}
	key := "a"

	outMap[key] = new(int)
	{
		key := "b"
		*(outMap[key]) = 1 //want "lacking guarding"
	}
}

func mixedSetShadowedConst() {
	outMap := map[string]*int{}
	key := "a"

	outMap[key] = new(int)
	{
		const key = "b"
		*(outMap[key]) = 1 //want "lacking guarding"
	}
}

func mixedSetConstShadowedConst() {
	outMap := map[string]*int{}
	const key = "a"

	outMap[key] = new(int)
	{
		const key = "b"
		*(outMap[key]) = 1 //want "lacking guarding"
	}
}

func mixedSetGoto() {
	outMap := map[string]*int{}
	key := "a"

	goto next
next:
	outMap[key] = new(int)
	*(outMap["a"]) = 1 //want "lacking guarding"
}

func mixedSetAnyMapDifferentIntTypes() {
	outMap := map[any]*int{}
	k1 := int(1)
	k2 := int64(1)

	outMap[k1] = new(int)
	*(outMap[k2]) = 1 //want "lacking guarding"
}

func mixedSetAnyMapNamedVsString() {
	outMap := map[any]*int{}
	key := myMapKey("a")

	outMap[key] = new(int)
	*(outMap["a"]) = 1 //want "lacking guarding"
}

func mixedSetPkgVar() {
	outMap := map[string]*int{}
	outMap[pkgKey] = new(int)
	*(outMap["a"]) = 1 //want "lacking guarding"
}

func mixedSetReassignedInNestedBlock() {
	outMap := map[string]*int{}
	key := "a"

	outMap[key] = new(int)
	{
		key = "b"
	}
	*(outMap["a"]) = 1 //want "lacking guarding"
}

func mixedSetNestedLoopInit() {
	outMap := map[string]*int{}
	for range 2 {
		for key := "a"; dummy; {
			outMap[key] = new(int)
			*(outMap["a"]) = 1 //want "lacking guarding"
		}
	}
}

func mixedSetAnyMapUntypedConstVsInt64() {
	outMap := map[any]*int{}
	const k1 = 1
	k2 := int64(1)

	outMap[k1] = new(int)
	*(outMap[k2]) = 1 //want "lacking guarding"
}

func mixedSetAnyMapBoolVsInt() {
	outMap := map[any]*int{}
	k1 := true
	k2 := 1

	outMap[k1] = new(int)
	*(outMap[k2]) = 1 //want "lacking guarding"
}

func mixedSetAddressTakenParenthesizedMethod() {
	outMap := map[myMapKey]*int{}
	key := myMapKey("a")

	outMap[key] = new(int)
	(key).change()
	*(outMap["a"]) = 1 //want "lacking guarding"
}
