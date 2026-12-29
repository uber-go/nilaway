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

// Go 1.22 [1] introduces a proper `types.Alias` type for type aliases. The current default is
// disabling such a feature. However, Go official doc suggests that it will be enabled in future Go
// releases. Therefore, here we explicitly set this to `1` to enable the feature to test NilAway's
// ability to handle it.
// [1]: https://tip.golang.org/doc/go1.22
//go:debug gotypesalias=1

package nilaway

import (
	"bytes"
	"encoding/gob"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"
	"go.uber.org/nilaway/assertion/function/functioncontracts"
	"go.uber.org/nilaway/config"
	"go.uber.org/nilaway/diagnostic"
	"go.uber.org/nilaway/nilawaytest"
	"go.uber.org/nilaway/util/analysishelper"
	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/analysistest"
	"golang.org/x/tools/go/analysis/checker"
	"golang.org/x/tools/go/packages"
)

func TestNilAway(t *testing.T) {
	t.Parallel()

	testdata := analysistest.TestData()

	// For descriptions of the purpose of each of the following tests, consult their source files
	// located in testdata/src/<package>.

	tests := []struct {
		name     string
		patterns []string
	}{
		{name: "Inference", patterns: []string{"go.uber.org/inference"}},
		{name: "Contracts", patterns: []string{"go.uber.org/contracts/..."}},
		{name: "TrustedFunc", patterns: []string{"go.uber.org/trustedfunc"}},
		{name: "ErrorReturn", patterns: []string{"go.uber.org/errorreturn", "go.uber.org/errorreturn/forwarded/...", "go.uber.org/errorreturn/typeswitch", "go.uber.org/errorreturn/typeswitch/shadownil"}},
		{name: "Maps", patterns: []string{"go.uber.org/maps"}},
		{name: "Slices", patterns: []string{"go.uber.org/slices"}},
		{name: "Arrays", patterns: []string{"go.uber.org/arrays"}},
		{name: "Channels", patterns: []string{"go.uber.org/channels"}},
		{name: "GoQuirks", patterns: []string{"go.uber.org/goquirks"}},
		{name: "GlobalVars", patterns: []string{"go.uber.org/globalvars"}},
		{name: "DeepNil", patterns: []string{"go.uber.org/deepnil"}},
		{name: "NilableTypes", patterns: []string{"go.uber.org/nilabletypes"}},
		{name: "HelloWorld", patterns: []string{"go.uber.org/helloworld"}},
		{name: "MultiFilePackage", patterns: []string{"go.uber.org/multifilepackage", "go.uber.org/multifilepackage/firstpackage", "go.uber.org/multifilepackage/secondpackage"}},
		{name: "MultipleAssignment", patterns: []string{"go.uber.org/multipleassignment"}},
		{name: "AnnotationParse", patterns: []string{"go.uber.org/annotationparse"}},
		{name: "NilCheck", patterns: []string{"go.uber.org/nilcheck"}},
		{name: "SimpleFlow", patterns: []string{"go.uber.org/simpleflow"}},
		{name: "LoopFlow", patterns: []string{"go.uber.org/loopflow"}},
		{name: "MethodImplementation", patterns: []string{"go.uber.org/methodimplementation/..."}},
		{name: "TransitiveFacts", patterns: []string{"go.uber.org/transitivefacts/..."}},
		{name: "NamedReturn", patterns: []string{"go.uber.org/namedreturn"}},
		{name: "IgnoreGenerated", patterns: []string{"go.uber.org/ignoregenerated"}},
		{name: "IgnorePackage", patterns: []string{"ignoredpkg1", "ignoredpkg2"}},
		{name: "Receivers", patterns: []string{"go.uber.org/receivers"}},
		{name: "Generics", patterns: []string{"go.uber.org/generics"}},
		{name: "FunctionContracts", patterns: []string{"go.uber.org/functioncontracts"}},
		{name: "Constants", patterns: []string{"go.uber.org/consts"}},
		{name: "LoopRange", patterns: []string{"go.uber.org/looprange"}},
		{name: "AbnormalFlow", patterns: []string{"go.uber.org/abnormalflow"}},
		{name: "NoLint", patterns: []string{"go.uber.org/nolint/..."}},
		{name: "FunctionValue", patterns: []string{"go.uber.org/functionvalue"}},
		{name: "Templ", patterns: []string{"go.uber.org/templ"}},
		{name: "CtrlflowIntrinsic", patterns: []string{"go.uber.org/zap"}},
	}

	// Run the selected fixtures together so shared dependencies and their facts
	// are analyzed only once. Each subtest registers its patterns before
	// t.Parallel and resumes after the parent has populated results.
	var patterns []string
	var results []*analysistest.Result
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Logf("Running test for packages %s", tt.patterns)
			patterns = append(patterns, tt.patterns...)
			t.Parallel()

			// A package pattern can match nothing even when the rest of the batch succeeds.
			for _, pattern := range tt.patterns {
				base, recursive := strings.CutSuffix(pattern, "/...")
				matched := slices.ContainsFunc(results, func(r *analysistest.Result) bool {
					path := r.Action.Package.PkgPath
					return path == base || (recursive && strings.HasPrefix(path, base+"/"))
				})
				require.True(t, matched, "no packages matched %s", pattern)
			}
		})
	}
	if len(patterns) > 0 {
		results = analysistest.Run(t, testdata, Analyzer, patterns...)
	}
}

func TestFacts(t *testing.T) {
	t.Parallel()
	testdata := analysistest.TestData()

	results := analysistest.Run(t, testdata, Analyzer, "go.uber.org/...")
	factStats := nilawaytest.RequireFactCodecs(t, results)

	const maxFactSizeKB = 1000
	t.Logf("Total fact bytes: %.2f KB", float32(factStats.TotalBytes)/1024)
	require.Positive(t, factStats.TotalBytes, "expected NilAway tests to export some facts")
	require.Less(t, factStats.TotalBytes, maxFactSizeKB*1024,
		"The gob encoded NilAway facts for all test code is too large (%.2f KB). "+
			"We expect the total to be less than %d KB. This heavily affects the artifact sizes of the facts NilAway "+
			"produces, so the cap should only be increased with justification and thorough testing.",
		float32(factStats.TotalBytes)/1024, maxFactSizeKB)
}

func TestStructInit(t *testing.T) { //nolint:paralleltest
	// We specifically do not set this test to be parallel since we need to enable the
	// experimental support for struct initialization to test this feature.
	err := config.Analyzer.Flags.Set(config.ExperimentalStructInitEnableFlag, "true")
	require.NoError(t, err)
	defer func() {
		err := config.Analyzer.Flags.Set(config.ExperimentalStructInitEnableFlag, "false")
		require.NoError(t, err)
	}()

	testdata := analysistest.TestData()
	analysistest.Run(t, testdata, Analyzer, "structinit/funcreturnfields", "structinit/local", "structinit/global", "structinit/paramfield", "structinit/paramsideeffect", "structinit/defaultfield")
}

func TestStructInitV2(t *testing.T) { //nolint:paralleltest
	err := config.Analyzer.Flags.Set(config.ExperimentalStructInitV2EnableFlag, "true")
	require.NoError(t, err)
	defer func() {
		err := config.Analyzer.Flags.Set(config.ExperimentalStructInitV2EnableFlag, "false")
		require.NoError(t, err)
	}()

	testdata := analysistest.TestData()
	analysistest.Run(t, testdata, Analyzer,
		"structinitv2/local",
		"structinitv2/returnerr",
		"structinitv2/limitations",
		"structinitv2/defaultfield",
		"structinitv2/deep",
		"structinitv2/crosspkg/app",
		"structinitv2/returncrosspkg/app",
		"structinitv2/crosspkgside/app",
		"structinitv2/paramfield",
		"structinitv2/paramsideeffect",
		"structinitv2/returnlocal",
		"structinitv2/returnzerovalue/app",
		"structinitv2/returnshape/app",
		"structinitv2/distributedguards",
	)
}

func TestAnonymousFunction(t *testing.T) { //nolint:paralleltest
	// We specifically do not set this test to be parallel since we need to enable the
	// experimental support for anonymous function to test this feature.
	err := config.Analyzer.Flags.Set(config.ExperimentalAnonymousFunctionFlag, "true")
	require.NoError(t, err)
	defer func() {
		err := config.Analyzer.Flags.Set(config.ExperimentalAnonymousFunctionFlag, "false")
		require.NoError(t, err)
	}()

	testdata := analysistest.TestData()
	analysistest.Run(t, testdata, Analyzer, "anonymousfunction")
}

func TestPrettyPrint(t *testing.T) { //nolint:paralleltest
	// We specifically do not set this test to be parallel such that this test is run separately
	// from the parallel tests. This makes it possible to set the pretty-print flag to true for
	// testing and false for the other tests.
	err := config.Analyzer.Flags.Set(config.PrettyPrintFlag, "true")
	require.NoError(t, err)
	defer func() {
		err := config.Analyzer.Flags.Set(config.PrettyPrintFlag, "false")
		require.NoError(t, err)
	}()

	testdata := analysistest.TestData()
	analysistest.Run(t, testdata, Analyzer, "prettyprint")
}

func TestGroupErrorMessages(t *testing.T) { //nolint:paralleltest
	// We specifically do not set this test to be parallel such that this test is run separately
	// from the parallel tests. This makes it possible to test the group error messages flag independently
	// without affecting the other tests.
	testdata := analysistest.TestData()

	defaultValue := config.Analyzer.Flags.Lookup(config.GroupErrorMessagesFlag).Value.String()

	err := config.Analyzer.Flags.Set(config.GroupErrorMessagesFlag, "true")
	require.NoError(t, err)
	analysistest.Run(t, testdata, Analyzer, "grouping/enabled")
	analysistest.Run(t, testdata, Analyzer, "grouping/errormessage")

	err = config.Analyzer.Flags.Set(config.GroupErrorMessagesFlag, "false")
	require.NoError(t, err)
	analysistest.Run(t, testdata, Analyzer, "grouping/disabled")

	// Reset the flag to its default value.
	defer func() {
		err := config.Analyzer.Flags.Set(config.GroupErrorMessagesFlag, defaultValue)
		require.NoError(t, err)
	}()
}

func TestExcludeTestFiles(t *testing.T) { //nolint:paralleltest
	// We specifically do not set this test to be parallel such that this test is run separately
	// from the parallel tests. This makes it possible to test the exclude-test-files flag independently
	// without affecting the other tests.
	testdata := analysistest.TestData()

	// Restrict analysis to the test package only, since the _test.go file pulls in the testing
	// infrastructure and its transitive dependencies, which would otherwise produce unrelated
	// diagnostics from stdlib.
	err := config.Analyzer.Flags.Set(config.IncludePkgsFlag, "excludetestfiles")
	require.NoError(t, err)

	// First, verify that diagnostics ARE produced for test files when flag is disabled.
	err = config.Analyzer.Flags.Set(config.ExcludeTestFilesFlag, "false")
	require.NoError(t, err)
	analysistest.Run(t, testdata, Analyzer, "excludetestfilesbaseline")

	// Then verify diagnostics are filtered when flag is enabled.
	err = config.Analyzer.Flags.Set(config.ExcludeTestFilesFlag, "true")
	require.NoError(t, err)
	analysistest.Run(t, testdata, Analyzer, "excludetestfiles")

	// Reset flags to their default values.
	defer func() {
		err := config.Analyzer.Flags.Set(config.ExcludeTestFilesFlag, "false")
		require.NoError(t, err)
		err = config.Analyzer.Flags.Set(config.IncludePkgsFlag, "")
		require.NoError(t, err)
	}()
}

func TestDriverAllowsSkippingTestPackageAnalysis(t *testing.T) { //nolint:paralleltest
	// Config flags are shared with the other analyzer tests.
	for _, name := range []string{
		config.IncludePkgsFlag,
		config.ExcludeTestFilesFlag,
		config.DriverAllowsSkippingTestPackageAnalysisFlag,
	} {
		prev := config.Analyzer.Flags.Lookup(name).Value.String()
		t.Cleanup(func() { require.NoError(t, config.Analyzer.Flags.Set(name, prev)) })
	}

	const pkgPath = "skiptestpackageanalysis"
	testdata := analysistest.TestData()
	pkgs, err := packages.Load(&packages.Config{
		Mode:  packages.LoadAllSyntax,
		Dir:   testdata,
		Env:   append(os.Environ(), "GOPATH="+testdata, "GO111MODULE=off", "GOWORK=off"),
		Tests: true,
	}, pkgPath)
	require.NoError(t, err)
	require.Zero(t, packages.PrintErrors(pkgs))

	const (
		libraryFile  = "library.go"
		internalFile = "internal_test.go"
		externalFile = "external_test.go"
	)
	const (
		library = iota
		mixed
		external
		numVariants
	)
	var roots [numVariants]*packages.Package
	for _, pkg := range pkgs {
		var files []string
		for _, name := range pkg.GoFiles {
			files = append(files, filepath.Base(name))
		}

		switch {
		case slices.Equal(files, []string{libraryFile}):
			require.Nil(t, roots[library])
			roots[library] = pkg
		case len(files) == 2 && slices.Contains(files, libraryFile) && slices.Contains(files, internalFile):
			require.Nil(t, roots[mixed])
			roots[mixed] = pkg
		case slices.Equal(files, []string{externalFile}):
			require.Nil(t, roots[external])
			roots[external] = pkg
		}
	}

	variants := make(map[*packages.Package]int, numVariants)
	for variant, root := range roots {
		require.NotNil(t, root, "missing variant %d", variant)
		variants[root] = variant
	}

	allDiagnostics := [numVariants][]string{{libraryFile}, {libraryFile, internalFile}, {externalFile}}
	//nolint:paralleltest // Each case changes the shared analyzer flags.
	for _, tt := range []struct {
		name        string
		filter      string
		driver      string
		skipTests   bool
		outOfScope  bool
		diagnostics [numVariants][]string
	}{
		{name: "neitherFlag", filter: "false", driver: "false", diagnostics: allDiagnostics},
		{name: "driverOnly", filter: "false", driver: "true", diagnostics: allDiagnostics},
		{name: "excludeOnly", filter: "true", driver: "false", diagnostics: [numVariants][]string{{libraryFile}, {libraryFile}, nil}},
		{name: "bothFlags", filter: "true", driver: "true", skipTests: true, diagnostics: [numVariants][]string{{libraryFile}, nil, nil}},
		{name: "outsideIncludeScope", filter: "false", driver: "false", outOfScope: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			include := pkgPath
			if tt.outOfScope {
				include = "unrelated"
			}

			require.NoError(t, config.Analyzer.Flags.Set(config.IncludePkgsFlag, include))
			require.NoError(t, config.Analyzer.Flags.Set(config.ExcludeTestFilesFlag, tt.filter))
			require.NoError(t, config.Analyzer.Flags.Set(config.DriverAllowsSkippingTestPackageAnalysisFlag, tt.driver))

			// The checker only retains results for root actions.
			graph, err := checker.Analyze([]*analysis.Analyzer{Analyzer, diagnostic.NoLintAnalyzer}, roots[:], nil)
			require.NoError(t, err)

			var reported, suppressions, contracts [numVariants]bool
			for action := range graph.All() {
				require.NoError(t, action.Err)
				variant, ok := variants[action.Package]
				if !ok {
					continue
				}

				skipped := tt.skipTests && variant != library
				switch action.Analyzer {
				case Analyzer:
					reported[variant] = true
					var files []string
					for _, finding := range action.Diagnostics {
						require.Contains(t, finding.Message, "dereferenced")
						filename := action.Package.Fset.Position(finding.Pos).Filename
						files = append(files, filepath.Base(filename))
					}

					require.ElementsMatch(t, tt.diagnostics[variant], files, action.Package.ID)
				case diagnostic.NoLintAnalyzer:
					suppressions[variant] = true
					result, ok := action.Result.(*analysishelper.Result[[]diagnostic.Range])
					require.True(t, ok, "missing nolint result for %s", action.Package.ID)
					require.NoError(t, result.Err)
					require.Equal(t, skipped, len(result.Res) == 0, action.Package.ID)
					require.Equal(t, !skipped, action.PackageFact(action.Package.Types, new(diagnostic.NoLint)), action.Package.ID)
				case functioncontracts.Analyzer:
					for _, fact := range action.AllObjectFacts() {
						if fact.Object.Pkg() == action.Package.Types {
							contracts[variant] = true
						}
					}
				}

				if skipped {
					for _, fact := range action.AllPackageFacts() {
						require.NotSame(t, action.Package.Types, fact.Package, "unexpected local fact %T from %s", fact.Fact, action.Analyzer.Name)
					}

					for _, fact := range action.AllObjectFacts() {
						require.NotSame(t, action.Package.Types, fact.Object.Pkg(), "unexpected local fact %T from %s", fact.Fact, action.Analyzer.Name)
					}
				}
			}

			for variant, root := range roots {
				require.True(t, reported[variant], root.ID)
				require.True(t, suppressions[variant], root.ID)
				require.Equal(t, !tt.outOfScope && (!tt.skipTests || variant == library), contracts[variant], root.ID)
			}
		})
	}
}

func TestPrintFullFilePath(t *testing.T) { //nolint:paralleltest
	// We specifically do not set this test to be parallel such that this test is run separately
	// from the parallel tests. This makes it possible to set the print-full-file-path flag to true for
	// testing and false for the other tests.
	err := config.Analyzer.Flags.Set(config.PrintFullFilePathFlag, "true")
	require.NoError(t, err)
	defer func() {
		err := config.Analyzer.Flags.Set(config.PrintFullFilePathFlag, "false")
		require.NoError(t, err)
	}()

	testdata := analysistest.TestData()
	analysistest.Run(t, testdata, Analyzer, "printfullfilepath")
}

func TestAnalyzerNames(t *testing.T) {
	t.Parallel()

	analyzers := nilawaytest.AllAnalyzers(t, Analyzer)
	require.Greater(t, len(analyzers), 1, "expected to find more than 1 analyzer")

	for _, a := range analyzers {
		require.True(t, strings.HasPrefix(a.Name, "nilaway"), "expected analyzer name %q to start with 'nilaway'", a.Name)
	}
}

func TestMain(m *testing.M) {
	flags := map[string]string{
		// Pretty print should be turned off for easier error message matching in test files.
		config.PrettyPrintFlag: "false",
		// Error message grouping should be turned off for easier matching in test files.
		config.GroupErrorMessagesFlag:    "false",
		config.ExcludeFileDocStringsFlag: "@generated,Code generated by",
		config.ExcludePkgsFlag:           "ignoredpkg1,ignoredpkg2",
	}
	for f, v := range flags {
		if err := config.Analyzer.Flags.Set(f, v); err != nil {
			fmt.Fprintf(os.Stderr, "Failed to set config flag %s with %s: %s", f, v, err)
			os.Exit(1)
		}
	}

	goleak.VerifyTestMain(m)
}

// TestAnalysisDeterminism compares externally visible outputs from fresh analyses,
// not repeated encodings of a single result or any particular internal ordering.
func TestAnalysisDeterminism(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ name, source string }{
		{name: "ContractCalls", source: `package determinism

func Fallback() *int

var choose bool

// The nil-input paths can return either an unknown value or nil. Both callees
// and their fallback are exported so their inferred facts reach downstream users.
func ZFirst(v *int) *int {
	if v != nil {
		return v
	}
	if choose {
		return Fallback()
	}
	return nil
}

func ASecond(v *int) *int {
	if v != nil {
		return v
	}
	if choose {
		return Fallback()
	}
	return nil
}

func Caller(v *int) *int {
	a := ASecond(v)
	b := ZFirst(v)
	if a != nil {
		return b
	}
	return ZFirst(v)
}

func OtherCaller(v *int) *int { return ASecond(ZFirst(v)) }

func Use() {
	print(*Caller(nil))
	print(*OtherCaller(new(int)))
}
`},
		{name: "Loops", source: `package determinism

type node struct {
	children                []*node
	extra, a, b, c, d, e, f *node
}

func Clone(v *node) *node {
	if v == nil {
		return nil
	}
	result := &node{}
	for _, child := range v.children {
		if child == nil {
			continue
		}
		for _, nested := range child.children {
			if nested != nil {
				result.children = append(result.children, nested)
			}
		}
	}
	if x := v.extra; x != nil {
		result.extra = x
	}
	for _, child := range v.children {
		if child != nil {
			result.children = append(result.children, child)
		}
	}
	if v.a != nil {
		result.a = v.a
	}
	if v.b != nil {
		result.b = v.b
	}
	if v.c != nil {
		result.c = v.c
	}
	if v.d != nil {
		result.d = v.d
	}
	if v.e != nil {
		result.e = v.e
	}
	if v.f != nil {
		result.f = v.f
	}
	return result
}
`},
		{name: "AlwaysSafeErrorReturns", source: `package determinism

// Several error-returning functions whose results are always non-nil, so
// each result site gets an always-safe determination recorded for export.
// Recording them in map iteration order would make the encoded package
// facts differ between identical analyses.
func AFirst() (*int, error)  { return new(int), nil }
func BSecond() (*int, error) { return new(int), nil }
func CThird() (*int, error)  { return new(int), nil }
func DFourth() (*int, error) { return new(int), nil }
`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			dir, cleanup, err := analysistest.WriteFiles(map[string]string{"go.uber.org/determinism/p.go": test.source})
			require.NoError(t, err)
			defer cleanup()
			pkgs, err := packages.Load(&packages.Config{
				Mode: packages.LoadAllSyntax, Dir: dir,
				Env: append(os.Environ(), "GOPATH="+dir, "GO111MODULE=off", "GOWORK=off"),
			}, "go.uber.org/determinism")
			require.NoError(t, err)
			require.Len(t, pkgs, 1)
			require.Empty(t, pkgs[0].Errors)
			var firstFacts map[string][]byte
			var firstDiagnostics []string
			for iteration := range 32 {
				graph, err := checker.Analyze([]*analysis.Analyzer{Analyzer}, pkgs, nil)
				require.NoError(t, err)
				facts := make(map[string][]byte)
				var diagnostics []string
				for action := range graph.All() {
					require.NoError(t, action.Err)
					for _, diagnostic := range action.Diagnostics {
						require.NotContains(t, diagnostic.Message, config.InternalPanicPrefix)
						diagnostics = append(diagnostics, fmt.Sprintf("%s:%s", action.Package.Fset.Position(diagnostic.Pos), diagnostic.Message))
					}
					encode := func(key string, fact analysis.Fact) {
						var buf bytes.Buffer
						require.NoError(t, gob.NewEncoder(&buf).Encode(fact))
						key = fmt.Sprintf("%s/%s/%s/%T", action.Package.PkgPath, action.Analyzer.Name, key, fact)
						require.NotContains(t, facts, key)
						facts[key] = buf.Bytes()
					}
					for _, fact := range action.AllPackageFacts() {
						if fact.Package == action.Package.Types {
							encode("package", fact.Fact)
						}
					}
					for _, fact := range action.AllObjectFacts() {
						if fact.Object.Pkg() == action.Package.Types {
							encode(fact.Object.String(), fact.Fact)
						}
					}
				}
				require.NotEmpty(t, facts, "the fixture must exercise fact export")
				if test.name == "ContractCalls" {
					require.NotEmpty(t, diagnostics, "the fixture must exercise nil-dereference diagnostics")
				}
				// Diagnostic enumeration order is not part of the analyzer's contract.
				slices.Sort(diagnostics)
				if iteration == 0 {
					firstFacts, firstDiagnostics = facts, diagnostics
					continue
				}
				require.Equal(t, firstFacts, facts, "exported facts changed on analysis %d", iteration)
				require.Equal(t, firstDiagnostics, diagnostics, "diagnostics changed on analysis %d", iteration)
			}
		})
	}
}
