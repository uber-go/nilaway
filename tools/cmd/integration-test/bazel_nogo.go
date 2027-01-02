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

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"go.uber.org/nilaway/tools/cmd/integration-test/project"
)

// BazelNogoDriver runs the checked-out NilAway analyzer with rules_go's nogo.
type BazelNogoDriver struct{}

// Run builds the shared test project with Bazel and collects nogo diagnostics.
func (*BazelNogoDriver) Run(p *project.Workspace) (map[Position][]string, error) {
	// Request the analysis artifacts without running the validation actions
	// that fail builds on findings. Compilation and analyzer errors still fail.
	if err := p.RunBazel("build", "//go.uber.org/...", "--norun_validations", "--output_groups=+nogo_fix"); err != nil {
		return nil, err
	}
	return collectNogoDiagnostics(filepath.Join(p.Root, "bazel-bin", "go.uber.org"))
}

func collectNogoDiagnostics(root string) (map[Position][]string, error) {
	collected := make(map[Position][]string)
	// rules_go writes a nogo.log only for targets with findings. The private
	// output base and single corpus build keep stale results out of this tree.
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.Name() != "nogo.log" {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := parseNogoLog(string(data), collected); err != nil {
			return fmt.Errorf("parse %q: %w", path, err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(collected) == 0 {
		return nil, errors.New("no NilAway diagnostics from nogo")
	}
	return collected, nil
}

var nogoPosition = regexp.MustCompile(`^go\.uber\.org/([^:\n]+\.go):([0-9]+):[0-9]+: `)

func parseNogoLog(log string, collected map[Position][]string) error {
	const header = "nogo: errors found by nogo during build-time code analysis:\n"
	text, ok := strings.CutPrefix(strings.ReplaceAll(log, "\r\n", "\n"), header)
	if !ok || text == "" {
		return fmt.Errorf("unexpected nogo log: %q", log)
	}
	// Flow messages contain source locations of their own. Split on the
	// analyzer name that nogo appends to each complete diagnostic.
	for text != "" {
		record, rest, ok := strings.Cut(text, " (nilaway)\n")
		match := nogoPosition.FindStringSubmatch(record)
		if !ok || match == nil {
			return fmt.Errorf("unexpected nogo diagnostic: %q", record)
		}
		line, err := strconv.Atoi(match[2])
		if err != nil {
			return err
		}
		pos := Position{Filename: match[1], Line: line}
		collected[pos] = append(collected[pos], record[len(match[0]):])
		text = rest
	}
	return nil
}
