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

package nilaway

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.uber.org/nilaway/accumulation"
	"go.uber.org/nilaway/config"
	"go.uber.org/nilaway/inference"
	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/checker"
	"golang.org/x/tools/go/packages"
)

const (
	_fxModule  = "go.uber.org/fx"
	_fxVersion = "v1.24.0"
)

var _fxScope = []string{_fxModule, "go.uber.org/dig", "go.uber.org/zap", "go.uber.org/multierr"}

type experimentalBenchmarkConfig struct {
	name         string
	structInit   bool
	structInitV2 bool
	anonFunc     bool
}

var _experimentalBenchmarkConfigs = []experimentalBenchmarkConfig{
	{name: "struct-init", structInit: true},
	{name: "struct-init-v2", structInitV2: true},
	{name: "anon-func", anonFunc: true},
	{name: "struct-init-v2+anon-func", structInitV2: true, anonFunc: true},
}

func BenchmarkNilAway(b *testing.B) {
	// The following selection of packages was chosen to cover a variety of scenarios while keeping benchmark time
	// reasonable. It includes generics, error-heavy packages, complex types, and so on. Add new packages with care
	// for the impact on CI time.
	for _, pattern := range []string{
		"strconv",
		"context",
		"encoding/json",
		"go/types",
		"reflect",
		"regexp",
		"sync",
	} {
		b.Run(pattern, func(b *testing.B) {
			benchmarkPackage(b, pattern)
		})
	}
}

func benchmarkPackage(b *testing.B, pattern string) {
	b.Helper()

	setBenchmarkFlags(b, pattern)
	pkgs := loadBenchmarkPackages(b, &packages.Config{
		Mode: packages.LoadAllSyntax | packages.NeedModule,
	}, pattern)
	runtime.GC()
	b.ReportAllocs()

	for b.Loop() {
		analyzeBenchmarkPackages(b, pkgs)
	}
}

// BenchmarkNilAwayExperimental tracks the cost of NilAway's experimental flags
// across a focused set of standard library packages that exercise each flag's
// known overhead. Each package is loaded once and reused across configs.
//
// Note: unlike the Fx benchmarks, stdlib benchmarks do not yet fail on
// recovered internal diagnostics because go/types with -experimental-struct-init
// hits a pre-existing panic in assertiontree.(*RootAssertionNode).triggerProductions.
func BenchmarkNilAwayExperimental(b *testing.B) {
	for _, pattern := range []string{
		"context",
		"regexp",
		"go/types",
		"encoding/json",
	} {
		b.Run(pattern, func(b *testing.B) {
			pkgs := loadBenchmarkPackages(b, &packages.Config{
				Mode: packages.LoadAllSyntax | packages.NeedModule,
			}, pattern)
			for _, cfg := range _experimentalBenchmarkConfigs {
				b.Run(cfg.name, func(b *testing.B) {
					setBenchmarkFlags(b, pattern)
					setExperimentalFlags(b, cfg)
					runtime.GC()
					b.ReportAllocs()

					for b.Loop() {
						analyzeBenchmarkPackages(b, pkgs)
					}
				})
			}
		})
	}
}

// BenchmarkNilAwayProject measures warm, in-process analysis of a realistic
// package graph. The corpus is prepared outside the benchmark, and neither
// loading nor validation is timed.
func BenchmarkNilAwayProject(b *testing.B) {
	roots := loadFxBenchmarkRoots(b)

	b.Run("fx-"+_fxVersion, func(b *testing.B) {
		scoped := fxScopedPackages(b, roots)
		setBenchmarkFlags(b, strings.Join(_fxScope, ","))
		validateFxBenchmark(b, scoped)
		runtime.GC()
		b.ReportAllocs()

		for b.Loop() {
			analyzeBenchmarkPackages(b, roots)
		}
	})
}

// BenchmarkNilAwayProjectExperimental measures the pinned Fx corpus with each
// experimental flag configuration. The corpus is loaded once and reused across
// configs, and each config is validated outside the timed loop.
func BenchmarkNilAwayProjectExperimental(b *testing.B) {
	roots := loadFxBenchmarkRoots(b)

	b.Run("fx-"+_fxVersion, func(b *testing.B) {
		scoped := fxScopedPackages(b, roots)
		for _, cfg := range _experimentalBenchmarkConfigs {
			b.Run(cfg.name, func(b *testing.B) {
				setBenchmarkFlags(b, strings.Join(_fxScope, ","))
				setExperimentalFlags(b, cfg)
				validateFxBenchmark(b, scoped)
				runtime.GC()
				b.ReportAllocs()

				for b.Loop() {
					analyzeBenchmarkPackages(b, roots)
				}
			})
		}
	})
}

func loadFxBenchmarkRoots(b *testing.B) []*packages.Package {
	b.Helper()

	dir := os.Getenv("NILAWAY_BENCH_FX_DIR")
	if dir == "" {
		const message = "set NILAWAY_BENCH_FX_DIR with .github/scripts/prepare-fx-benchmark.sh"
		if os.Getenv("NILAWAY_BENCH_REQUIRE_FX") == "1" {
			b.Fatal(message)
		}

		b.Skip(message)
	}

	// The preparation script supplies the module's canonical cache directory.
	// Use that cache for corpus imports even if the CodSpeed Go runner
	// replaces GOMODCACHE when launching benchmarks.
	dir = filepath.Clean(dir)
	namespace := filepath.Dir(dir)
	cache := filepath.Dir(namespace)
	if filepath.Base(namespace) != "go.uber.org" || filepath.Base(dir) != "fx@"+_fxVersion || !filepath.IsAbs(cache) {
		b.Fatalf("expected %s@%s in an absolute Go module cache path, got %q", _fxModule, _fxVersion, dir)
	}

	roots := loadBenchmarkPackages(b, &packages.Config{
		Dir:  dir,
		Mode: packages.LoadAllSyntax | packages.NeedModule,
		Env: append(os.Environ(),
			"GOWORK=off", "GOENV=off", "GO111MODULE=on", "GOTOOLCHAIN=local",
			"GOPACKAGESDRIVER=off", "GOPROXY=off", "GONOPROXY=none", "GOFLAGS=-mod=readonly", "GOMODCACHE="+cache,
			"GOOS=linux", "GOARCH=amd64", "GOAMD64=v1", "CGO_ENABLED=0",
		),
	}, ".")
	if len(roots) != 1 || roots[0].PkgPath != _fxModule {
		b.Fatalf("expected the Fx library root in %q, got %v", dir, roots)
	}
	if m := roots[0].Module; m == nil || m.Path != _fxModule {
		b.Fatalf("expected a standalone %s module at %q, got %v", _fxModule, dir, m)
	}

	return roots
}

func fxScopedPackages(b *testing.B, roots []*packages.Package) []*packages.Package {
	b.Helper()

	var scoped []*packages.Package
	packages.Visit(roots, func(pkg *packages.Package) bool {
		if pkg.Module != nil && slices.Contains(_fxScope, pkg.Module.Path) {
			scoped = append(scoped, pkg)
		}

		return true
	}, nil)
	const scopedPackages = 22
	if len(scoped) != scopedPackages {
		b.Fatalf("unexpected Fx workload: got %d in-scope packages, want %d", len(scoped), scopedPackages)
	}

	return scoped
}

// validateFxBenchmark marks every in-scope package as a root on a separate run so
// that recovered internal diagnostics from dependencies are visible. Counting
// checker actions alone would not detect an include filter that excludes those
// packages from NilAway's analysis.
func validateFxBenchmark(b *testing.B, scoped []*packages.Package) {
	b.Helper()

	graph := analyzeBenchmarkPackages(b, scoped)
	assertNoInternalDiagnostics(b, graph)

	exportingModules := make(map[string]bool)
	for action := range graph.All() {
		pkg := action.Package
		if action.Analyzer != accumulation.Analyzer || pkg.PkgPath == _fxModule ||
			pkg.Module == nil || !slices.Contains(_fxScope, pkg.Module.Path) {
			continue
		}

		for _, fact := range action.AllPackageFacts() {
			if m, ok := fact.Fact.(*inference.InferredMap); ok && fact.Package == pkg.Types && m.Len() > 0 {
				exportingModules[pkg.Module.Path] = true
				break
			}
		}
	}
	for _, module := range _fxScope {
		if !exportingModules[module] {
			b.Fatalf("Fx workload must produce dependency facts in %s", module)
		}
	}
}

func assertNoInternalDiagnostics(b *testing.B, graph *checker.Graph) {
	b.Helper()

	for action := range graph.All() {
		for _, d := range action.Diagnostics {
			if strings.Contains(d.Message, config.InternalPanicPrefix) || strings.HasPrefix(d.Message, "INTERNAL ERROR(s):") {
				b.Fatalf("internal diagnostic analyzing %s: %s", action.Package.PkgPath, d.Message)
			}
		}
	}
}

func setBenchmarkFlags(b *testing.B, include string) {
	b.Helper()

	setFlag(b, config.IncludePkgsFlag, include)
	setFlag(b, config.PrettyPrintFlag, "false")
	setFlag(b, config.GroupErrorMessagesFlag, "false")
	setFlag(b, config.ExcludePkgsFlag, "")
	setFlag(b, config.ExcludeFileDocStringsFlag, "")
	setFlag(b, config.ExperimentalStructInitEnableFlag, "false")
	setFlag(b, config.ExperimentalStructInitV2EnableFlag, "false")
	setFlag(b, config.ExperimentalAnonymousFunctionFlag, "false")
	setFlag(b, config.PrintFullFilePathFlag, "false")
	setFlag(b, config.ExcludeTestFilesFlag, "false")
	setFlag(b, config.DriverAllowsSkippingTestPackageAnalysisFlag, "false")
}

func setExperimentalFlags(b *testing.B, cfg experimentalBenchmarkConfig) {
	b.Helper()

	setFlag(b, config.ExperimentalStructInitEnableFlag, strconv.FormatBool(cfg.structInit))
	setFlag(b, config.ExperimentalStructInitV2EnableFlag, strconv.FormatBool(cfg.structInitV2))
	setFlag(b, config.ExperimentalAnonymousFunctionFlag, strconv.FormatBool(cfg.anonFunc))
}

func loadBenchmarkPackages(b *testing.B, cfg *packages.Config, pattern string) []*packages.Package {
	b.Helper()

	pkgs, err := packages.Load(cfg, pattern)
	if err != nil {
		b.Fatal(err)
	}

	if len(pkgs) == 0 {
		b.Fatalf("no packages loaded for %q", pattern)
	}

	if packages.PrintErrors(pkgs) > 0 {
		b.Fatal("errors loading packages (see above)")
	}

	return pkgs
}

func analyzeBenchmarkPackages(b *testing.B, pkgs []*packages.Package) *checker.Graph {
	b.Helper()

	graph, err := checker.Analyze([]*analysis.Analyzer{Analyzer}, pkgs, nil)
	if err != nil {
		b.Fatal(err)
	}

	for action := range graph.All() {
		if action.Err != nil {
			b.Fatalf("analysis of %s with %s failed: %v", action.Package.PkgPath, action.Analyzer.Name, action.Err)
		}
	}

	return graph
}

func setFlag(b *testing.B, name, value string) {
	b.Helper()

	f := config.Analyzer.Flags.Lookup(name)
	if f == nil {
		b.Fatalf("unknown flag %q", name)
	}

	prev := f.Value.String()
	if err := config.Analyzer.Flags.Set(name, value); err != nil {
		b.Fatalf("set %s: %v", name, err)
	}

	b.Cleanup(func() {
		if err := config.Analyzer.Flags.Set(name, prev); err != nil {
			b.Errorf("restore %s: %v", name, err)
		}
	})
}
