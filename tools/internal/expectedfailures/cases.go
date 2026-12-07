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

// Package expectedfailures compares the same issue reproducers on two NilAway revisions.
package expectedfailures

import (
	"crypto/sha256"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	corpusPath   = "testdata/expectedfailures"
	packagesPath = "src/go.uber.org/xfail"
	maxCases     = 100
	maxSource    = 64 << 10
)

var issueID = regexp.MustCompile(`^issue([1-9][0-9]{0,8})$`)

type fixture struct {
	source  []byte
	targets []target
}

type target struct {
	line        int
	wantFinding bool
}

func readCorpus(tree string) (map[string]fixture, error) {
	root := tree
	for i, part := range strings.Split(corpusPath+"/"+packagesPath, "/") {
		root = filepath.Join(root, part)
		stat, err := os.Lstat(root)
		switch {
		case i <= 1 && os.IsNotExist(err):
			return nil, nil
		case err != nil:
			return nil, err
		case !stat.IsDir():
			return nil, fmt.Errorf("corpus path is not a directory: %s", root)
		}
	}

	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}

	if len(entries) > maxCases {
		return nil, fmt.Errorf("corpus exceeds %d issues", maxCases)
	}

	cases := make(map[string]fixture, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || !issueID.MatchString(name) {
			return nil, fmt.Errorf("invalid issue directory %q", name)
		}

		dir := filepath.Join(root, name)
		files, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}

		if len(files) != 1 || files[0].Name() != "case.go" || files[0].Type()&fs.ModeType != 0 {
			return nil, fmt.Errorf("%s must contain only a regular case.go", name)
		}

		info, err := files[0].Info()
		if err != nil {
			return nil, err
		}

		if info.Size() > maxSource {
			return nil, fmt.Errorf("%s case.go exceeds %d bytes", name, maxSource)
		}

		source, err := os.ReadFile(filepath.Join(dir, "case.go"))
		if err != nil {
			return nil, err
		}

		f, err := parseFixture(name, source)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}

		cases[name] = f
	}

	return cases, nil
}

func parseFixture(id string, source []byte) (fixture, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "case.go", source, parser.ParseComments)
	if err != nil {
		return fixture{}, err
	}

	if file.Name.Name != id || len(file.Imports) != 0 {
		return fixture{}, fmt.Errorf("expected package %s with no imports", id)
	}

	// Require a syntax node from a function body on each marked line, not just text
	// before the comment (such as a package clause, block comment, or closing brace).
	codeLines := make(map[int]bool)
	ast.Inspect(file, func(n ast.Node) bool {
		body, ok := n.(*ast.BlockStmt)
		if !ok {
			return true
		}

		ast.Inspect(body, func(node ast.Node) bool {
			switch node.(type) {
			case *ast.BlockStmt, *ast.EmptyStmt:
			case ast.Expr, ast.Stmt:
				codeLines[fset.PositionFor(node.Pos(), false).Line] = true
			}

			return true
		})
		return false
	})

	var targets []target
	for _, group := range file.Comments {
		for _, c := range group.List {
			text := strings.TrimSpace(strings.TrimPrefix(c.Text, "//"))
			if strings.HasPrefix(c.Text, "//line ") || strings.Contains(c.Text, "/*line ") ||
				strings.HasPrefix(text, "go:build") || strings.HasPrefix(text, "+build") ||
				strings.HasPrefix(strings.TrimLeft(c.Text, "/ "), "nolint") {
				return fixture{}, fmt.Errorf("build constraints, line directives, and nolint directives are not supported")
			}

			if !strings.Contains(c.Text, "xfail:") {
				continue
			}

			pos := fset.PositionFor(c.Pos(), false)
			if !strings.HasPrefix(c.Text, "//") || !codeLines[pos.Line] || (text != "xfail:fn" && text != "xfail:fp") {
				return fixture{}, fmt.Errorf("invalid xfail marker on line %d", pos.Line)
			}

			targets = append(targets, target{line: pos.Line, wantFinding: text == "xfail:fn"})
		}
	}

	if len(targets) == 0 || len(targets) > 20 {
		return fixture{}, fmt.Errorf("expected 1–20 xfail target lines")
	}

	return fixture{source: source, targets: targets}, nil
}

func (f fixture) digest() string { return fmt.Sprintf("%x", sha256.Sum256(f.source)) }
