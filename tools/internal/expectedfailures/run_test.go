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
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSnapshot(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git := func(args ...string) string {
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
	git("commit", "--allow-empty", "-qm", "before harness")
	absent := git("rev-parse", "HEAD")
	write := func(path, text string) {
		t.Helper()
		name := filepath.Join(dir, path)
		require.NoError(t, os.MkdirAll(filepath.Dir(name), 0o700))
		require.NoError(t, os.WriteFile(name, []byte(text), 0o600))
		git("add", "--", path)
	}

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
		{absent, noJudge, head, "exact base"},
	} {
		output.Reset()
		failed, err := Run(t.Context(), invocationDir, tt.base, tt.merge, tt.head, &output)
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

	require.NoError(t, os.WriteFile(filepath.Join(dir, probeSource), []byte("dirty base judge"), 0o600))
	_, err := Run(t.Context(), invocationDir, base, merge, head, &output)
	require.ErrorContains(t, err, "uncommitted changes")
	git("restore", "--", probeSource)

	git("checkout", "-q", "--detach", absent)
	_, err = Run(t.Context(), dir, absent, noJudge, head, &output)
	require.ErrorContains(t, err, "base harness not available")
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
			require.Empty(t, result["issue7"])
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
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	out, err := command(ctx, t.TempDir(), "sleep", "5")
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Nil(t, out)
}
