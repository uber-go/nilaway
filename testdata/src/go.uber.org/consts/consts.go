// This packages tests the behavior of nilaway on constants.
package consts

import (
	"math"
	"unsafe"

	"go.uber.org/consts/lib"
)

var dummy bool

func unevaluatedOperands() {
	var p *struct{ field int }

	// Go computes these from the struct layout without dereferencing p.
	_ = unsafe.Sizeof(*p)
	_ = unsafe.Alignof(p.field)
	_ = unsafe.Offsetof(p.field)

	// Here len and cap use the array's fixed length without evaluating p.field.
	_ = len([1]int{p.field})
	_ = cap([1]int{p.field})

	// Building the slice evaluates p.field, which panics because p is nil.
	_ = len([]int{p.field}) //want "accessed field"
}

// tests for checking index expressions as constants both built-in and user defined (declared locally and in another package)
func testConst(i int) string {
	nonnilStr := "1"
	mp := map[string]*string{"a": &nonnilStr}
	switch i {
	case 0:
		// local const
		const key = "key"
		if mp[key] == nil || *mp[key] == "" {
			return "nil"
		} else {
			return *mp[key]
		}
	case 1:
		// local const created from a another package const
		const key = lib.MyStrConst
		if mp[key] == nil || *mp[key] == "" {
			return "nil"
		} else {
			return *mp[key]
		}
	case 2:
		// another package const
		if mp == nil || mp[lib.MyStrConst] == nil || *mp[lib.MyStrConst] == "" {
			return "nil"
		} else {
			return *mp[lib.MyStrConst]
		}
	case 3:
		var v = lib.MyStrConst
		if mp[v] == nil || *mp[v] == "" {
			return "nil"
		}
	case 4:
		// write and read from the same map
		if dummy {
			mp[lib.MyStrConst] = new(string)
			return *mp[lib.MyStrConst]
		}
		mp[lib.MyStrConst] = nil
		return *mp[lib.MyStrConst] //want "dereferenced"
	case 5:
		// built-in
		mp2 := make(map[float64]*string)
		if mp2[math.Pi] == nil || *mp2[math.Pi] == "" {
			return "nil"
		} else {
			return *mp2[math.Pi]
		}
	}
	return ""
}

var unexportedGlobalVar string = "local"

// tests for checking the behavior of indexing with a global variable.
// nonnil(mp, mp[])
func testGlobalVar(mp map[string]*string, i int) string {
	switch i {
	case 0:
		// locally defined unexported global variable
		if mp[unexportedGlobalVar] == nil || *mp[unexportedGlobalVar] == "" {
			return "nil"
		} else {
			return *mp[unexportedGlobalVar]
		}
	case 2:
		// global variable defined in another package
		if mp == nil || mp[lib.MyGlobalVar] == nil || *mp[lib.MyGlobalVar] == "" {
			return "nil"
		} else {
			return *mp[lib.MyGlobalVar]
		}
	}
	return ""
}
