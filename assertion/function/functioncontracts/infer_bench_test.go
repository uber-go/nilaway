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

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"
)

func buildSSAFunction(t testing.TB, source, name string) *ssa.Function {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "p.go", source, 0)
	require.NoError(t, err)
	pkg, _, err := ssautil.BuildPackage(&types.Config{}, fset, types.NewPackage("p", "p"), []*ast.File{file}, 0)
	require.NoError(t, err)
	fn := pkg.Func(name)
	require.NotNil(t, fn)
	return fn
}

func BenchmarkInferContracts(b *testing.B) {
	for _, branches := range []int{1, 9, 10} {
		b.Run(fmt.Sprintf("branches=%d", branches), func(b *testing.B) {
			var src strings.Builder
			src.WriteString(`package p
				type T struct { F0,F1,F2,F3,F4,F5,F6,F7,F8,F9 *int }
				func f(p *T) *T {
					if p == nil { return nil }
					r := new(T)
			`)
			for i := range branches {
				fmt.Fprintf(&src, "if p.F%d != nil { r.F%d = p.F%d }\n", i, i, i)
			}

			src.WriteString("return r\n}")
			fn := buildSSAFunction(b, src.String(), "f")
			if branches == 10 {
				// Ten independent branches reach the table cap.
				require.Empty(b, inferContracts(fn))
			} else {
				require.Equal(b, Contracts{{Ins: []ContractVal{NonNil}, Outs: []ContractVal{NonNil}}}, inferContracts(fn))
			}

			b.ReportAllocs()
			for b.Loop() {
				inferContracts(fn)
			}
		})
	}
}
