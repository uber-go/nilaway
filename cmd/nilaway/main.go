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

// main package makes it possible to build NilAway as a standalone code checker that can be
// independently invoked to check other packages. It also makes it possible to run cpu and mem
// profiles on NilAway through command line arguments when analyzing packages.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"go.uber.org/nilaway"
	"go.uber.org/nilaway/config"
	"go.uber.org/nilaway/util/analysishelper"
	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/singlechecker"
)

// Analyzer is identical to the one in nilaway.go, except that it overrides the run function for
// extra filtering of errors, since the singlechecker does not support error suppression like other
// popular linter drivers.
var Analyzer = &analysis.Analyzer{
	Name:       nilaway.Analyzer.Name,
	Doc:        nilaway.Analyzer.Doc,
	Run:        run,
	FactTypes:  nilaway.Analyzer.FactTypes,
	ResultType: nilaway.Analyzer.ResultType,
	Requires:   nilaway.Analyzer.Requires,
}

var (
	// _includeErrorsInFiles is a driver flag for specifying the list of file prefixes to only report errors.
	_includeErrorsInFiles string
	// _excludeErrorsInFiles is a driver flag for specifying the list of file prefixes to not report errors.
	_excludeErrorsInFiles string
)

func run(p *analysis.Pass) (interface{}, error) {
	pass := analysishelper.NewEnhancedPass(p)
	// NilAway by default analyzes all packages, including dependencies. Even if specified to
	// exclude packages from analysis via configurations, NilAway can still report errors on
	// packages that are not analyzed if the nilness flow happens within the analyzed package, but
	// the flow concerns a struct that is in an excluded package. The usual way to handle them is
	// to suppress them at the driver level, but singlechecker does not support that yet. Therefore,
	// here we add extra logic to filter the errors.

	// Properly parse the error suppression flags.
	includes, err := parseFilePrefixes(_includeErrorsInFiles)
	if err != nil {
		return nil, fmt.Errorf("parse file prefixes for error inclusion: %w", err)
	}
	excludes, err := parseFilePrefixes(_excludeErrorsInFiles)
	if err != nil {
		return nil, fmt.Errorf("parse file prefixes for error exclusion: %w", err)
	}

	// Override the report function to add error filtering logic.
	report := pass.Report
	pass.Report = func(d analysis.Diagnostic) {
		p := pass.Fset.File(d.Pos).Name()
		for _, e := range excludes {
			if strings.HasPrefix(p, e) {
				return
			}
		}

		for _, i := range includes {
			if strings.HasPrefix(p, i) {
				report(d)
				return
			}
		}
	}

	// Delegate the real analysis run to the original nilaway analyzer.
	return nilaway.Analyzer.Run(p)
}

// parseFilePrefixes parses the comma-separated list of file prefixes, converts them to absolute
// file paths, and returns them as a slice.
func parseFilePrefixes(s string) ([]string, error) {
	if s == "" {
		return nil, nil
	}

	// Convert the file paths to absolute paths.
	var list []string
	for entry := range strings.SplitSeq(s, ",") {
		if entry = strings.TrimSpace(entry); entry == "" {
			continue
		}
		p, err := filepath.Abs(entry)
		if err != nil {
			return nil, fmt.Errorf("convert %q to absolute path: %w", entry, err)
		}
		list = append(list, p)
	}
	if len(list) == 0 {
		return nil, fmt.Errorf("no file prefixes found in %q", s)
	}
	return list, nil
}

// versionFlagValue rewrites a bare -V (or --V) to -V=full, the value the
// singlechecker's version flag expects. Its help says "print version and exit",
// so `nilaway -V` should print the version instead of failing with
// "unsupported flag value: -V=true" (#130).
func versionFlagValue(args []string) []string {
	return rewriteVersionFlag(args, flagTakesValue)
}

// rewriteVersionFlag rewrites a bare -V to -V=full only where -V is a flag: it
// stops at "--" or at the first argument that is not a flag, and it steps over
// the value of a flag that takes one. So `nilaway ./pkg -V`, `nilaway -- -V`
// and `nilaway -include-pkgs -V ./...` are left alone.
func rewriteVersionFlag(args []string, takesValue func(name string) bool) []string {
	out := append([]string(nil), args...)
	for i := 1; i < len(out); i++ {
		arg := out[i]
		if arg == "--" || arg == "-" || !strings.HasPrefix(arg, "-") {
			// Flag parsing stops here, so nothing after it is a flag.
			break
		}
		name, _, hasValue := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		if name == "V" && !hasValue {
			out[i] = "-V=full"
			continue
		}
		if !hasValue && takesValue(name) {
			i++ // This argument is the flag's value, not a flag.
		}
	}
	return out
}

// driverValueFlags take a value and are registered by the singlechecker after
// this rewrite runs, so flag.Lookup cannot answer for them yet. Without them,
// `nilaway -cpuprofile cpu.out -V` stopped at cpu.out and left -V alone, and
// `nilaway -cpuprofile -V ./pkg` rewrote the profile file name it passes.
var driverValueFlags = map[string]bool{
	"c":          true,
	"cpuprofile": true,
	"debug":      true,
	"memprofile": true,
	"tags":       true,
	"trace":      true,
}

// flagTakesValue reports whether the registered flag named name wants a value.
// An unknown flag is treated as a boolean, because only a registered flag can
// answer.
func flagTakesValue(name string) bool {
	if driverValueFlags[name] {
		return true
	}
	f := flag.Lookup(name)
	if f == nil {
		return false
	}
	bf, ok := f.Value.(interface{ IsBoolFlag() bool })
	return !ok || !bf.IsBoolFlag()
}

func main() {
	// For better UX, we lift the flags from config.Analyzer to the top level so that users can
	// specify them without having to specify the analyzer name ("nilaway_config").
	// For example, without lifting the flags, we will have to use `multichecker` to run the
	// top-level NilAway analyzer _and_ the config analyzer. Users will have to specify flags as
	// the following (directed to the "nilaway_config" analyzer):
	//
	// `nilaway -nilaway_config.flag1 <VALUE1> -nilaway_config.flag2 <VALUE> ./...`
	//
	// With this, the flags will be exposed at the top level, making "nilaway_config" analyzer
	// transparent to the users:
	//
	// `nilaway -flag1 <VALUE1> -flag2 <VALUE> ./...`
	//
	config.Analyzer.Flags.VisitAll(func(f *flag.Flag) {
		// The standalone driver does not guarantee separate analysis of library code.
		if f.Name != config.DriverAllowsSkippingTestPackageAnalysisFlag {
			flag.Var(f.Value, f.Name, f.Usage)
		}
	})

	// Add two more flags to the driver for error suppression since singlechecker does not support it.
	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to get working directory: %v\n", err)
		os.Exit(1)
	}
	flag.StringVar(&_includeErrorsInFiles, "include-errors-in-files", wd, "A comma-separated list of file prefixes to report errors, default is current working directory.")
	flag.StringVar(&_excludeErrorsInFiles, "exclude-errors-in-files", "", "A comma-separated list of file prefixes to exclude from error reporting. This takes precedence over include-errors-in-files.")

	os.Args = versionFlagValue(os.Args)
	singlechecker.Main(Analyzer)
}
