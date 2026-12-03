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

package expectedfailures

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSnapshot(t *testing.T) {
	t.Parallel()
	dir, git, write := testRepo(t)

	git("commit", "--allow-empty", "-qm", "before harness")
	absent := git("rev-parse", "HEAD")

	write(probeSource, "base probe")
	write("tools/cmd/expected-failures/main.go", "base judge")
	git("commit", "-qm", "base judge")
	base := git("rev-parse", "HEAD")
	invocationDir := filepath.Join(dir, "tools")
	tree := git("rev-parse", "HEAD^{tree}")
	write(probeSource, "candidate probe")
	git("commit", "-qm", "candidate judge")
	head := git("rev-parse", "HEAD")
	candidateTree := git("rev-parse", "HEAD^{tree}")
	merge := git("commit-tree", candidateTree, "-p", base, "-p", head, "-m", "merge")
	wrongBase := git("commit-tree", tree, "-p", head, "-p", base, "-m", "wrong parents")
	noJudge := git("commit-tree", tree, "-p", absent, "-p", head, "-m", "no judge")
	git("checkout", "-q", "--detach", base)
	var output bytes.Buffer
	for _, tt := range []struct{ base, merge, head, wantError string }{
		{base, merge, head, ""},
		{base, merge, absent, "merge parents"},
		{base, wrongBase, head, "merge parents"},
		{base, head, head, "merge parents"},
		{"HEAD", merge, head, "requires full"},
		{base, merge, "", "requires full"},
		{absent, noJudge, head, "exact base"},
	} {
		output.Reset()
		failed, err := Run(t.Context(), invocationDir, tt.base, tt.merge, tt.head, true, &output)
		require.False(t, failed)
		if tt.wantError != "" {
			require.ErrorContains(t, err, tt.wantError)
			continue
		}

		require.NoError(t, err)
		require.Contains(t, output.String(), "No tracked reproducers; no comparison.")
		require.Contains(t, output.String(), "PR changes the harness")
		require.Equal(t, base, git("rev-parse", "HEAD"))
		require.NotContains(t, git("worktree", "list"), "nilaway-expected-failures-")
	}

	missingSHA := strings.Repeat("0", 40)
	output.Reset()
	failed, err := Run(t.Context(), invocationDir, missingSHA, merge, head, true, &output)
	require.Error(t, err)
	require.False(t, failed)
	require.Contains(t, output.String(), "PR snapshot: base `"+missingSHA+"`, head `"+head+"`, merge `"+merge+"`.")

	git("checkout", "-q", "--detach", base)
	write(".github/workflows/expected-failures-comment.yml", "edited comment workflow")
	git("commit", "-qm", "edit comment workflow")
	commentHead := git("rev-parse", "HEAD")
	commentMerge := git("commit-tree", git("rev-parse", "HEAD^{tree}"), "-p", base, "-p", commentHead, "-m", "merge comment workflow")
	git("checkout", "-q", "--detach", base)
	output.Reset()
	failed, err = Run(t.Context(), invocationDir, base, commentMerge, commentHead, true, &output)
	require.NoError(t, err)
	require.False(t, failed)
	require.Contains(t, output.String(), "PR changes the harness")

	require.NoError(t, os.WriteFile(filepath.Join(dir, probeSource), []byte("dirty base judge"), 0o600))
	_, err = Run(t.Context(), invocationDir, base, merge, head, true, &output)
	require.ErrorContains(t, err, "uncommitted changes")
	git("restore", "--", probeSource)

	git("checkout", "-q", "--detach", absent)
	_, err = Run(t.Context(), dir, absent, noJudge, head, true, &output)
	require.ErrorContains(t, err, "base harness not available")
}

func TestSnapshotUsesFrozenFixtureAndBaseProbe(t *testing.T) {
	t.Parallel()
	dir, git, write := testRepo(t)
	fixturePath := filepath.Join(corpusPath, packagesPath, "issue7", "case.go")
	write(fixturePath, validFixture)
	write("go.mod", "module example.invalid/harness\n\ngo 1.26.0\n")
	write("tools/cmd/expected-failures/main.go", "base judge")
	// The probe hashes the staged fixture itself, so comparing replacement
	// bytes on either side would fail the run's digest check.
	write(probeSource, `package main
import ("crypto/sha256"; "fmt"; "os"; "path/filepath"; "strings")
func main() {
  source, err := os.ReadFile(filepath.Join(os.Args[1], "src", "go.uber.org", "xfail", "issue7", "case.go"))
  if err != nil { panic(err) }
  if strings.Contains(string(source), "notDefined") { panic("replacement fixture is not valid") }
  fmt.Printf("{\"Version\":1,\"Cases\":[{\"ID\":\"issue7\",\"SHA256\":\"%x\",\"Lines\":[3]}]}", sha256.Sum256(source))
}`)
	git("commit", "-qm", "base fixture and probe")
	base := git("rev-parse", "HEAD")
	write(fixturePath, strings.Replace(validFixture, "*p", "notDefined", 1))
	write(probeSource, "invalid Go: candidate probe must not be built")
	git("commit", "-qm", "edit fixture and probe")
	head := git("rev-parse", "HEAD")
	merge := git("commit-tree", git("rev-parse", "HEAD^{tree}"), "-p", base, "-p", head, "-m", "merge")
	git("checkout", "-q", "--detach", base)

	var output bytes.Buffer
	failed, err := Run(t.Context(), filepath.Join(dir, "tools"), base, merge, head, true, &output)
	require.NoError(t, err)
	require.True(t, failed, "an unvalidated fixture edit must not pass")
	require.Contains(t, output.String(), "Edited | 0/2 → 0/2 | Unchanged known failure")
	require.Contains(t, output.String(), "Edits to tracked reproducers are not supported")
	require.Contains(t, output.String(), "PR changes the harness")

	output.Reset()
	failed, err = Run(t.Context(), filepath.Join(dir, "tools"), base, base, "", false, &output)
	require.NoError(t, err)
	require.False(t, failed)
	require.Contains(t, output.String(), "Local comparison")
	require.Contains(t, output.String(), "|  | 0/2 → 0/2 | Unchanged known failure |  |  |")
}

func testRepo(t *testing.T) (dir string, git func(...string) string, write func(string, string)) {
	t.Helper()
	dir = t.TempDir()
	if runtime.GOOS == "windows" {
		t.Cleanup(func() {
			_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
				if err == nil && !d.IsDir() {
					_ = os.Chmod(path, 0o600)
				}
				return nil
			})
		})
	}
	git = func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", out)
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	git("config", "user.email", "nilaway@example.invalid")
	git("config", "user.name", "NilAway Test")
	git("config", "commit.gpgsign", "false")
	write = func(path, text string) {
		t.Helper()
		name := filepath.Join(dir, path)
		require.NoError(t, os.MkdirAll(filepath.Dir(name), 0o700))
		require.NoError(t, os.WriteFile(name, []byte(text), 0o600))
		git("add", "--", path)
	}

	return dir, git, write
}

func TestProbeProcess(t *testing.T) {
	t.Parallel()
	f, err := parseFixture("issue7", []byte(validFixture))
	require.NoError(t, err)
	cases := map[string]selected{"issue7": {fixture: f}}
	for _, tt := range []struct{ name, source, wantError string }{
		{"valid zero findings", `package main
import "fmt"
func main() { fmt.Print(` + "`" + `{"Version":1,"Cases":[{"ID":"issue7","SHA256":"` + f.digest() + `","Lines":[]}]}` + "`" + `) }`, ""},
		{"compile error", "package main\nfunc main() { missing() }", "build probe"},
		{"internal error", `package main
import ("os"; "fmt")
func main() { fmt.Fprintln(os.Stderr, "INTERNAL ERROR(s) at position 1"); os.Exit(2) }`, "INTERNAL ERROR(s)"},
		{"no result", "package main\nfunc main() {}", "decode probe result"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			source := filepath.Join(dir, "probe.go")
			require.NoError(t, os.WriteFile(source, []byte(tt.source), 0o600))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.invalid/probe\n\ngo 1.26.0\n"), 0o600))
			result, err := probe(t.Context(), dir, source, "test", dir, []string{"issue7"}, cases)
			if tt.wantError != "" {
				require.ErrorContains(t, err, tt.wantError)
				require.Nil(t, result)
				return
			}

			require.NoError(t, err)
			require.Contains(t, result, "issue7")
			require.Empty(t, result["issue7"].lines)
			require.Empty(t, result["issue7"].invalid)
		})
	}
}

func TestReadCorpus(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cases, err := readCorpus(dir)
	require.NoError(t, err)
	require.Empty(t, cases)

	root := filepath.Join(dir, corpusPath, packagesPath, "issue7")
	require.NoError(t, os.MkdirAll(root, 0o700))
	path := filepath.Join(root, "case.go")
	require.NoError(t, os.WriteFile(path, []byte(validFixture), 0o600))
	cases, err = readCorpus(dir)
	require.NoError(t, err)
	require.Equal(t, []byte(validFixture), cases["issue7"].source)

	require.NoError(t, os.WriteFile(filepath.Join(root, "extra.go"), nil, 0o600))
	_, err = readCorpus(dir)
	require.ErrorContains(t, err, "only a regular case.go")

	incomplete := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(incomplete, corpusPath), 0o700))
	_, err = readCorpus(incomplete)
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestCommandTimeout(t *testing.T) {
	t.Parallel()
	if slices.Contains(os.Args, "sleep-helper") {
		time.Sleep(5 * time.Second)
		return
	}

	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	out, err := command(ctx, t.TempDir(), os.Args[0], "-test.run=^TestCommandTimeout$", "--", "sleep-helper")
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.ErrorContains(t, err, filepath.Base(os.Args[0]))
	require.Nil(t, out)
}
