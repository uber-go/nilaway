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

package project

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

//go:embed .bazelversion BUILD.bazel nilaway/BUILD.bazel nogo.json
var bazelFiles embed.FS

//go:embed MODULE.bazel.template
var bazelModuleTemplate string

func (p *Workspace) prepareBazel(repoRoot string) error {
	// Bazel compiles NilAway into the nogo binary. Copy the sources so Gazelle
	// can generate BUILD files in each package without modifying the checkout.
	if err := p.copyNilAwaySources(repoRoot); err != nil {
		return fmt.Errorf("copy NilAway sources: %w", err)
	}
	if err := os.CopyFS(p.Root, bazelFiles); err != nil {
		return fmt.Errorf("copy Bazel configuration: %w", err)
	}
	values := map[string]string{"GoVersion": strings.TrimPrefix(runtime.Version(), "go")}
	if err := writeTemplate(filepath.Join(p.Root, "MODULE.bazel"), bazelModuleTemplate, values); err != nil {
		return err
	}

	// CI sets GOTOOLCHAIN=local, but Bazelisk may require a newer Go version.
	install := exec.Command("go", "install", "github.com/bazelbuild/bazelisk@latest")
	install.Dir = p.Root
	install.Env = append(install.Environ(), "GOBIN="+p.Root, "GOTOOLCHAIN=auto")
	if out, err := install.CombinedOutput(); err != nil {
		return fmt.Errorf("install Bazelisk: %w\n%s", err, out)
	}
	if err := p.RunBazel("mod", "tidy"); err != nil {
		return err
	}
	return p.RunBazel("run", "//:gazelle", "--", "-repo_root="+p.Root)
}

func (p *Workspace) copyNilAwaySources(repoRoot string) error {
	workspace, err := os.Stat(p.Root)
	if err != nil {
		return err
	}
	src := os.DirFS(repoRoot)
	excludedRoots := []string{"bin", "build", "reports", "tools"}
	return fs.WalkDir(src, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		hidden := path != "." && strings.HasPrefix(path, ".")
		if hidden || entry.Name() == "testdata" || slices.Contains(excludedRoots, path) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}

		dst := filepath.Join(p.Root, "nilaway", path)
		if entry.IsDir() {
			// Skip the workspace to avoid recursively copying it into itself.
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if os.SameFile(info, workspace) {
				return fs.SkipDir
			}
			return os.Mkdir(dst, 0755)
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		data, err := fs.ReadFile(src, path)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, data, 0644)
	})
}

func (p *Workspace) bazelOutputBase() string {
	return filepath.Join(p.Root, "bazel-output")
}

func (p *Workspace) cleanBazel() error {
	// Avoid starting a server just to clean up if setup failed before Bazel ran.
	if _, err := os.Stat(p.bazelOutputBase()); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	// Stop the workspace's server and let Bazel remove its read-only outputs.
	return p.RunBazel("clean", "--expunge")
}

// RunBazel runs a command with the workspace's private output base and server.
func (p *Workspace) RunBazel(command string, args ...string) error {
	startup := []string{
		"--ignore_all_rc_files",
		"--output_base=" + p.bazelOutputBase(),
		command,
	}
	cmd := exec.Command(filepath.Join(p.Root, "bazelisk"), append(startup, args...)...)
	cmd.Dir = p.Root
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("bazel %s: %w\n%s", command, err, out)
	}
	return nil
}
