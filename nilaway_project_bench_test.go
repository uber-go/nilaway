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
	"strings"
	"testing"

	"go.uber.org/nilaway/accumulation"
	"go.uber.org/nilaway/config"
	"go.uber.org/nilaway/inference"
	"golang.org/x/tools/go/packages"
)

const (
	_grpcModule  = "google.golang.org/grpc"
	_grpcVersion = "v1.72.2"
)

// BenchmarkNilAwayProject measures warm, in-process analysis of a realistic
// package graph. The corpus is prepared outside the benchmark, and neither
// loading nor validation is timed.
func BenchmarkNilAwayProject(b *testing.B) {
	dir := os.Getenv("NILAWAY_BENCH_GRPC_DIR")
	if dir == "" {
		const message = "set NILAWAY_BENCH_GRPC_DIR with .github/scripts/prepare-grpc-benchmark.sh"
		if os.Getenv("NILAWAY_BENCH_REQUIRE_GRPC") == "1" {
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
	if filepath.Base(namespace) != "google.golang.org" || filepath.Base(dir) != "grpc@"+_grpcVersion || !filepath.IsAbs(cache) {
		b.Fatalf("expected %s@%s in an absolute Go module cache path, got %q", _grpcModule, _grpcVersion, dir)
	}

	b.Run("grpc-"+_grpcVersion, func(b *testing.B) {
		setBenchmarkFlags(b, _grpcModule)
		roots := loadBenchmarkPackages(b, &packages.Config{
			Dir:  dir,
			Mode: packages.LoadAllSyntax | packages.NeedModule,
			Env: append(os.Environ(),
				"GOWORK=off", "GOENV=off", "GO111MODULE=on", "GOTOOLCHAIN=local",
				"GOPACKAGESDRIVER=off", "GOPROXY=off", "GONOPROXY=none", "GOFLAGS=-mod=readonly", "GOMODCACHE="+cache,
				"GOOS=linux", "GOARCH=amd64", "GOAMD64=v1", "CGO_ENABLED=0",
			),
		}, ".")
		if len(roots) != 1 || roots[0].PkgPath != _grpcModule {
			b.Fatalf("expected the gRPC library root in %q, got %v", dir, roots)
		}
		if m := roots[0].Module; m == nil || m.Path != _grpcModule {
			b.Fatalf("expected a standalone %s module at %q, got %v", _grpcModule, dir, m)
		}

		validateGRPCBenchmark(b, roots)
		b.ReportAllocs()

		for b.Loop() {
			analyzeBenchmarkPackages(b, roots)
		}
	})
}

// validateGRPCBenchmark marks every owned package as a root on a separate run so
// that recovered internal diagnostics from dependencies are visible. Counting
// checker actions alone would not detect an include filter that excludes those
// packages from NilAway's analysis.
func validateGRPCBenchmark(b *testing.B, roots []*packages.Package) {
	b.Helper()

	var owned []*packages.Package
	packages.Visit(roots, func(pkg *packages.Package) bool {
		if pkg.PkgPath == _grpcModule || strings.HasPrefix(pkg.PkgPath, _grpcModule+"/") {
			owned = append(owned, pkg)
		}

		return true
	}, nil)
	const ownedPackages = 60
	if len(owned) != ownedPackages {
		b.Fatalf("unexpected gRPC workload: got %d project packages, want %d", len(owned), ownedPackages)
	}

	graph := analyzeBenchmarkPackages(b, owned)
	dependencyExporters := 0
	for action := range graph.All() {
		for _, d := range action.Diagnostics {
			if strings.Contains(d.Message, config.InternalPanicPrefix) || strings.HasPrefix(d.Message, "INTERNAL ERROR(s):") {
				b.Fatalf("internal diagnostic analyzing %s: %s", action.Package.PkgPath, d.Message)
			}
		}

		if action.Analyzer != accumulation.Analyzer || !strings.HasPrefix(action.Package.PkgPath, _grpcModule+"/") {
			continue
		}

		for _, fact := range action.AllPackageFacts() {
			if m, ok := fact.Fact.(*inference.InferredMap); ok && fact.Package == action.Package.Types && m.Len() > 0 {
				dependencyExporters++
				break
			}
		}
	}
	if dependencyExporters < 2 {
		b.Fatalf("gRPC workload must produce facts in multiple dependencies, got %d", dependencyExporters)
	}
}
