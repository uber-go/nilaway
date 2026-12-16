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
This is a test for checking that a call through a function value which is statically known to hold a
declared function (e.g. a package-level variable initialized with a function, or a local variable
initialized with one) is analyzed as a call to that function, so nilability flows into the callee's
parameters. Function values that cannot be resolved, or that may be reassigned, keep the previous
behaviour and are not analyzed.
*/

package functionvalue

type config struct {
	value string
}

// accessedPackageVarParam is reported when a caller reaches it through a function value held in a
// package-level variable
func accessedPackageVarParam(cfg *config) {
	_ = cfg.value //want "accessed field"
}

var packageFuncValue = accessedPackageVarParam

func callThroughPackageVar(cfg *config) {
	packageFuncValue(cfg)
}

func usePackageVar() {
	callThroughPackageVar(nil)
}

// accessedLocalVarParam is reported when a caller reaches it through a local function value
func accessedLocalVarParam(cfg *config) {
	_ = cfg.value //want "accessed field"
}

func callThroughLocalVar(cfg *config) {
	fn := accessedLocalVarParam
	fn(cfg)
}

func useLocalVar() {
	callThroughLocalVar(nil)
}

// a function value that is reassigned somewhere in the package may not hold the function it was
// declared with, so calls through it are left alone
func accessedReassignedParam(cfg *config) {
	_ = cfg.value
}

func safeParam(cfg *config) {
	if cfg != nil {
		_ = cfg.value
	}
}

var reassignedFuncValue = accessedReassignedParam

func reassign() {
	reassignedFuncValue = safeParam
}

func callThroughReassignedVar(cfg *config) {
	reassignedFuncValue(cfg)
}

func useReassignedVar() {
	callThroughReassignedVar(nil)
}

// a function value received as a parameter has no known target, so it is left alone
func accessedParamParam(cfg *config) {
	_ = cfg.value
}

func callThroughParam(fn func(*config), cfg *config) {
	fn(cfg)
}

func useParam() {
	callThroughParam(accessedParamParam, nil)
}

// an exported package-level variable can be reassigned by an importing package, so its
// initializer is not the only value it can hold and calls through it are left alone
func accessedExportedParam(cfg *config) {
	_ = cfg.value
}

var ExportedFuncValue = accessedExportedParam

func callThroughExportedVar(cfg *config) {
	ExportedFuncValue(cfg)
}

func useExportedVar() {
	callThroughExportedVar(nil)
}

// a function value whose address is taken can be assigned through the pointer without the
// analysis seeing the assignment, so calls through it are left alone
func accessedAddressTakenParam(cfg *config) {
	_ = cfg.value
}

func safeAddressTakenParam(cfg *config) {
	if cfg != nil {
		_ = cfg.value
	}
}

var addressTakenFuncValue = accessedAddressTakenParam

func writeThroughAddressPointer() {
	p := &addressTakenFuncValue
	*p = safeAddressTakenParam
}

func callThroughAddressTakenVar(cfg *config) {
	addressTakenFuncValue(cfg)
}

func useAddressTakenVar() {
	callThroughAddressTakenVar(nil)
}

// a function value that a range assignment overwrites, including from inside an enclosing
// closure, may not hold the function it was declared with, so calls through it are left alone
func accessedRangeAssignedParam(cfg *config) {
	_ = cfg.value
}

func callThroughRangeAssignedVar(cfg *config) {
	fn := accessedRangeAssignedParam
	assign := func(values []func(*config)) {
		for _, fn = range values {
			_ = fn
		}
	}
	assign(nil)
	fn(cfg)
}

func useRangeAssignedVar() {
	callThroughRangeAssignedVar(nil)
}

// a method value stored in a variable is bound to a receiver instead of naming a declared
// function, so calls through it are left alone
type methodHolder struct{}

func (methodHolder) accessedMethodParam(cfg *config) {
	_ = cfg.value
}

func callThroughMethodValue(cfg *config) {
	holder := methodHolder{}
	fn := holder.accessedMethodParam
	fn(cfg)
}

func useMethodValue() {
	callThroughMethodValue(nil)
}
