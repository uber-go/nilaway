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
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const probeSource = "tools/internal/expectedfailures/probe/main.go"

var fullSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Run compares committed refs from the repository in dir.
// PR mode must be invoked from a clean copy of the base's harness, not the candidate's.
func Run(ctx context.Context, dir, baseRef, candidateRef, head string, pr bool, w io.Writer) (bool, error) {
	if pr {
		if !fullSHA.MatchString(baseRef) || !fullSHA.MatchString(candidateRef) || !fullSHA.MatchString(head) {
			return false, fmt.Errorf("PR mode requires full base, candidate and head SHAs")
		}

		if _, err := fmt.Fprintf(w, "## Expected Failures\n\nPR snapshot: base `%s`, head `%s`, merge `%s`.\n\n", baseRef, head, candidateRef); err != nil {
			return false, err
		}
	} else if head != "" {
		return false, fmt.Errorf("a PR head SHA requires PR mode")
	}

	git := func(args ...string) (string, error) {
		out, err := command(ctx, dir, "git", args...)
		return strings.TrimSpace(string(out)), err
	}

	root, err := git("rev-parse", "--show-toplevel")
	if err != nil {
		return false, err
	}

	base, err := git("rev-parse", "--verify", "--end-of-options", baseRef+"^{commit}")
	if err != nil {
		return false, err
	}

	candidate, err := git("rev-parse", "--verify", "--end-of-options", candidateRef+"^{commit}")
	if err != nil {
		return false, err
	}

	mode := "Local comparison"
	if pr {
		parents, err := git("-c", "log.showSignature=false", "show", "-s", "--format=%P", candidate)
		if err != nil {
			return false, err
		}

		if parents != base+" "+head {
			return false, fmt.Errorf("merge parents do not match the PR event's base and head")
		}

		checkedOut, err := git("rev-parse", "HEAD")
		if err != nil {
			return false, err
		}

		if checkedOut != base {
			return false, fmt.Errorf("PR mode must run from the exact base checkout")
		}

		for _, path := range []string{probeSource, "tools/cmd/expected-failures", "tools/internal/expectedfailures"} {
			if _, err := git("cat-file", "-e", base+":"+path); err != nil {
				return false, fmt.Errorf("base harness not available: %w", err)
			}
		}

		// The CLI runs from tools/ via Make and Actions. Anchor repository-relative pathspecs at the root.
		paths := []string{":/Makefile", ":/tools/go.mod", ":/tools/go.sum", ":/tools/cmd/expected-failures", ":/tools/internal/expectedfailures"}
		changed, err := git(append([]string{"status", "--porcelain", "--untracked-files=all", "--"}, paths...)...)
		if err != nil {
			return false, err
		}

		if changed != "" {
			return false, fmt.Errorf("base harness has uncommitted changes")
		}

		diff, err := git(append([]string{"diff", "--name-only", base, candidate, "--"}, append(paths, ":/.github/workflows/expected-failures.yml", ":/.github/workflows/expected-failures-comment.yml")...)...)
		if err != nil {
			return false, err
		}

		if diff != "" {
			if _, err := fmt.Fprint(w, "The PR changes the harness, workflow or Makefile; review those changes separately.\n\n"); err != nil {
				return false, err
			}
		}

		mode = "Base-owned PR comparison"
	} else {
		if _, err := fmt.Fprintf(w, "## Expected Failures\n\nLocal comparison using the current checkout's harness: base `%s`, candidate `%s`.\n\n", base, candidate); err != nil {
			return false, err
		}
	}

	version, err := command(ctx, root, "go", "env", "GOVERSION")
	if err != nil {
		return false, err
	}

	if _, err := fmt.Fprintf(w, "%s, toolchain `%s`.\n\n", mode, strings.TrimSpace(string(version))); err != nil {
		return false, err
	}

	tmp, err := os.MkdirTemp("", "nilaway-expected-failures-")
	if err != nil {
		return false, err
	}

	defer func() { _ = os.RemoveAll(tmp) }()
	// Go may canonicalize the GOPATH through a symlink (for example /var on macOS).
	resolvedTmp, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		return false, err
	}
	tmp = resolvedTmp

	baseTree := filepath.Join(tmp, "base")
	candidateTree := filepath.Join(tmp, "candidate")
	for _, entry := range []struct{ tree, sha string }{{baseTree, base}, {candidateTree, candidate}} {
		if _, err := git("-c", "core.hooksPath="+os.DevNull, "worktree", "add", "--quiet", "--detach", entry.tree, entry.sha); err != nil {
			return false, err
		}

		defer func(tree string) {
			if _, err := command(context.Background(), root, "git", "worktree", "remove", "--force", tree); err != nil {
				fmt.Fprintln(os.Stderr, "temporary worktree cleanup:", err)
			}
		}(entry.tree)
	}

	before, err := readCorpus(baseTree)
	if err != nil {
		return false, fmt.Errorf("base corpus: %w", err)
	}

	after, err := readCorpus(candidateTree)
	if err != nil {
		return false, fmt.Errorf("candidate corpus: %w", err)
	}

	cases := selectCases(before, after)
	if len(cases) == 0 {
		_, err := fmt.Fprintln(w, "No tracked reproducers; no comparison.")
		return false, err
	}

	ids := sortedIssueIDs(cases)
	// Stage a separate copy for each probe, so accidental changes in one cannot affect the other.
	source := filepath.Join(root, probeSource)
	baseResults, err := probe(ctx, tmp, source, "base", baseTree, ids, cases)
	if err != nil {
		return false, fmt.Errorf("base: %w", err)
	}

	candidateResults, err := probe(ctx, tmp, source, "candidate", candidateTree, ids, cases)
	if err != nil {
		return false, fmt.Errorf("candidate: %w", err)
	}

	summary, failed := report(cases, baseResults, candidateResults)
	_, err = fmt.Fprint(w, summary)
	return failed, err
}

func probe(ctx context.Context, tmp, source, label, tree string, ids []string, cases map[string]selected) (map[string]caseResult, error) {
	corpus := filepath.Join(tmp, label+"-corpus")
	for _, id := range ids {
		dir := filepath.Join(corpus, packagesPath, id)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}

		if err := os.WriteFile(filepath.Join(dir, "case.go"), cases[id].source, 0o600); err != nil {
			return nil, err
		}
	}

	binary := filepath.Join(tmp, label+"-probe")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	if _, err := command(ctx, tree, "go", "build", "-mod=readonly", "-trimpath", "-o", binary, source); err != nil {
		return nil, fmt.Errorf("build probe: %w", err)
	}

	data, err := command(ctx, corpus, binary, append([]string{corpus}, ids...)...)
	if err != nil {
		return nil, fmt.Errorf("run probe: %w", err)
	}

	return decode(data, cases)
}

func command(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOENV=off", "GOFLAGS=", "GO111MODULE=", "GOWORK=off", "GOTOOLCHAIN=local", "GOOS=", "GOARCH=", "GOAMD64=", "GOARM64=", "GOEXPERIMENT=")
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.Output()
	if ctx.Err() != nil {
		var stderr []byte
		if exit, ok := err.(*exec.ExitError); ok {
			stderr = exit.Stderr
		}
		if len(stderr) > 0 {
			return nil, fmt.Errorf("%s: %w: %q", filepath.Base(name), ctx.Err(), stderr)
		}
		return nil, fmt.Errorf("%s: %w", filepath.Base(name), ctx.Err())
	}

	if exit, ok := err.(*exec.ExitError); ok {
		// Keep unexpected analyzer output out of the summary and quote it for Actions logs.
		return nil, fmt.Errorf("%s: %w: %q", filepath.Base(name), err, exit.Stderr)
	}

	return out, err
}
