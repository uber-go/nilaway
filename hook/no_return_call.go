//  Copyright (c) 2025 Uber Technologies, Inc.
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

package hook

import (
	"go/ast"
	"regexp"
	"slices"

	"go.uber.org/nilaway/util/analysishelper"
)

// IsNoReturnCall returns whether the specific call expression terminates the program unconditionally.
// It is used to model certain 3rd party or stdlib functions where the control flow construction
// is not able to infer the function is no-return. For example:
//
// `zap.Fatal`-related: they have complex logic that eventually calls a hook that is almost always
// configured to just panic (but we cannot infer that purely from code).
//
// `testing.TB.Fatal`-related: they are interface methods without implementations.
func IsNoReturnCall(pass *analysishelper.EnhancedPass, call *ast.CallExpr) bool {
	return slices.ContainsFunc(_terminatingCalls, func(sig trustedSig) bool { return sig.matchCall(pass, call) })
}

var _terminatingCalls = []trustedSig{
	// Bazel/nogo doesn't analyze the standard library, so ctrlflow can't
	// import no-return facts for these functions.
	{
		kind:           _func,
		enclosingRegex: regexp.MustCompile(`^os$`),
		nameRegex:      regexp.MustCompile(`^Exit$`),
	},
	{
		kind:           _func,
		enclosingRegex: regexp.MustCompile(`^runtime$`),
		nameRegex:      regexp.MustCompile(`^Goexit$`),
	},
	{
		kind:           _func,
		enclosingRegex: regexp.MustCompile(`^log$`),
		nameRegex:      regexp.MustCompile(`^Fatal(f|ln)?$`),
	},
	// `zap.Logger.Fatal`
	{
		kind:           _method,
		enclosingRegex: regexp.MustCompile(`^(stubs/)?go\.uber\.org/zap.Logger$`),
		nameRegex:      regexp.MustCompile(`^Fatal$`),
	},
	// `zap.SugaredLogger.Fatal` / `zap.SugaredLogger.Fatalf` / `zap.SugaredLogger.Fatalln` / `zap.SugaredLogger.Fatalw`
	{
		kind:           _method,
		enclosingRegex: regexp.MustCompile(`^(stubs/)?go\.uber\.org/zap.SugaredLogger$`),
		nameRegex:      regexp.MustCompile(`^Fatal(f|ln|w)?$`),
	},
	// matchCall looks at the method's declared receiver. For tb.Fatal() on a
	// testing.TB that's the interface itself. For t.Fatal() on a *testing.T
	// it's *testing.common, embedded by testing.T, testing.B and testing.F.
	{
		kind:           _method,
		enclosingRegex: regexp.MustCompile(`^testing\.(TB|common)$`),
		nameRegex:      regexp.MustCompile(`^(Fatal|Fatalf|SkipNow|Skip|Skipf)$`),
	},
}
