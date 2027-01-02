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

package functioncontracts

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

func BenchmarkInferContracts(b *testing.B) {
	b.Run("noFacts", func(b *testing.B) {
		function := buildSSAFunction(b, `package benchpkg

var flag bool

func benchmarkFunction(x *int) *int {
	if flag {
		return nil
	}
	return x
}
`)
		b.ReportAllocs()
		for b.Loop() {
			_ = inferContracts(function)
		}
	})

	// 1, 2 stay below _indexThreshold (8); 9 reaches 512 tables through deriveContracts;
	// 10 hits _maxNumTablesPerBlock (1024) at the return block.
	for _, branchCount := range []int{1, 2, 9, 10} {
		b.Run(fmt.Sprintf("branches=%d", branchCount), func(b *testing.B) {
			function := buildSSAFunction(b, branchFunctionSource(branchCount))
			b.ReportAllocs()
			for b.Loop() {
				_ = inferContracts(function)
			}
		})
	}

	b.Run("loop", func(b *testing.B) {
		function := buildSSAFunction(b, `package benchpkg

var repeat bool

func unknownPtr() *int

func benchmarkFunction(x *int) *int {
	y := x
	for repeat {
		p := unknownPtr()
		if p == nil {
			y = x
		} else {
			y = p
		}
	}
	if x == nil {
		return nil
	}
	return y
}
`)
		b.ReportAllocs()
		for b.Loop() {
			_ = inferContracts(function)
		}
	})

	b.Run("overflow", func(b *testing.B) {
		function := buildSSAFunction(b, overflowFunctionSource(65, 8))
		b.ReportAllocs()
		for b.Loop() {
			_ = inferContracts(function)
		}
	})
}

func branchFunctionSource(branchCount int) string {
	var declarations, checks strings.Builder
	for i := range branchCount {
		fmt.Fprintf(&declarations, "\tv%d := unknownPtr()\n", i)
		fmt.Fprintf(&checks, "\tif v%d != nil {\n\t\tvs = append(vs, unknownPtr())\n\t}\n", i)
	}
	return fmt.Sprintf(`package benchpkg

func unknownPtr() *int

func benchmarkFunction(x []*int) []*int {
%s	if x == nil {
		return nil
	}
	vs := x
%s	return vs
}
`, declarations.String(), checks.String())
}

func overflowFunctionSource(guardCount, branchCount int) string {
	var body strings.Builder
	for i := range guardCount {
		fmt.Fprintf(&body, "\tg%d := unknownPtr()\n\tif g%d == nil {\n\t\tpanic(\"nil\")\n\t}\n", i, i)
	}
	for i := range branchCount {
		fmt.Fprintf(&body, "\tw%d := unknownPtr()\n", i)
	}
	body.WriteString("\tif x == nil {\n\t\treturn nil\n\t}\n\tvs := x\n")
	for i := range branchCount {
		fmt.Fprintf(&body, "\tif w%d != nil {\n\t\tvs = append(vs, unknownPtr())\n\t}\n", i)
	}
	body.WriteString("\treturn vs\n")
	return fmt.Sprintf("package benchpkg\n\nfunc unknownPtr() *int\n\nfunc benchmarkFunction(x []*int) []*int {\n%s}\n", body.String())
}

func buildSSAFunction(tb testing.TB, source string) *ssa.Function {
	tb.Helper()

	fileSet := token.NewFileSet()
	file, err := parser.ParseFile(fileSet, "bench.go", source, 0)
	if err != nil {
		tb.Fatalf("parse source: %v", err)
	}
	packageObject := types.NewPackage(file.Name.Name, file.Name.Name)
	ssaPackage, _, err := ssautil.BuildPackage(&types.Config{}, fileSet, packageObject, []*ast.File{file}, ssa.InstantiateGenerics)
	if err != nil {
		tb.Fatalf("build SSA package: %v", err)
	}
	function := ssaPackage.Func("benchmarkFunction")
	if function == nil {
		tb.Fatal("benchmarkFunction not found in SSA package")
	}
	return function
}
