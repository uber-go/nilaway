#  Copyright (c) 2026 Uber Technologies, Inc.
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

"""Run the action wrapper with both the pinned NilAway CLI and HEAD cmd/nilaway."""

import contextlib
import io
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import run as action


ACTION = Path(__file__).resolve().parent
WORKSPACE = ACTION.parents[2]
FIXTURES = (ACTION / "testdata").relative_to(WORKSPACE)
MISSING_VERSION = "v0.0.0-nilaway-action-smoke-version-does-not-exist"
EXPERIMENTAL_FLAGS = {
    "experimental-anonymous-function": 14,
    "experimental-struct-init": 8,
    "experimental-struct-init-v2": 8,
}


def build_action_env(
    *,
    workspace,
    runner_temp,
    working_dir,
    fail_on_findings,
    version="",
    packages="./...",
    exclude_pkgs="",
    exclude_file_docstrings="",
    exclude_test_files="false",
    experimental=None,
    go_env=None,
):
    output = runner_temp / "output"
    summary = runner_temp / "summary"
    env = {
        **{k: v for k, v in os.environ.items() if not k.startswith("NILAWAY_")},
        "GOFLAGS": " ",
        "GITHUB_WORKSPACE": str(workspace),
        "RUNNER_TEMP": str(runner_temp),
        "GITHUB_OUTPUT": str(output),
        "GITHUB_STEP_SUMMARY": str(summary),
        "NILAWAY_WORKING_DIRECTORY": str(working_dir),
        "NILAWAY_PACKAGES": packages,
        "NILAWAY_EXCLUDE_PKGS": exclude_pkgs,
        "NILAWAY_EXCLUDE_FILE_DOCSTRINGS": exclude_file_docstrings,
        "NILAWAY_EXCLUDE_TEST_FILES": exclude_test_files,
        "NILAWAY_FAIL_ON_FINDINGS": fail_on_findings,
        "NILAWAY_VERSION": version,
    }
    env.pop("GOWORK", None)
    env.pop("CGO_ENABLED", None)
    for name in EXPERIMENTAL_FLAGS:
        key = "NILAWAY_" + name.upper().replace("-", "_")
        env[key] = "true" if name == experimental else "false"
    if go_env is not None:
        env.update(go_env)
    return env, output, summary


class IntegrationTest(unittest.TestCase):
    def run_wrapper(
        self,
        fixture,
        *,
        fail_on_findings,
        version="",
        go_env=None,
        experimental=None,
        packages="./...",
        exclude_pkgs="",
        exclude_file_docstrings="",
        exclude_test_files="false",
        workspace=WORKSPACE,
    ):
        with tempfile.TemporaryDirectory(ignore_cleanup_errors=True) as temp:
            runner_temp = Path(temp).resolve()
            env, output, summary = build_action_env(
                workspace=workspace,
                runner_temp=runner_temp,
                working_dir=fixture,
                fail_on_findings=fail_on_findings,
                version=version,
                packages=packages,
                exclude_pkgs=exclude_pkgs,
                exclude_file_docstrings=exclude_file_docstrings,
                exclude_test_files=exclude_test_files,
                experimental=experimental,
                go_env=go_env,
            )
            result = subprocess.run(
                [sys.executable, "-I", "-X", "utf8", str(ACTION / "run.py")],
                cwd=runner_temp, env=env, capture_output=True, encoding="utf-8", check=False,
            )
            return (
                result,
                output.read_text(encoding="utf-8") if output.exists() else "",
                summary.read_text(encoding="utf-8") if summary.exists() else "",
            )

    def test_nested_module_annotation_and_internal_test_deduplication(self):
        result, output, summary = self.run_wrapper(
            FIXTURES / "cross-package", fail_on_findings="false",
        )
        log = result.stdout + result.stderr
        self.assertEqual(result.returncode, 0, log)
        # consumer/ has an internal consumer_test.go; findings must not double-count.
        self.assertEqual(output, "finding-count=1\n", log)
        path = (FIXTURES / "cross-package/consumer/consumer.go").as_posix()
        self.assertTrue(
            result.stdout.startswith(f"::warning title=NilAway,file={path},line=5,col=28::"),
            log,
        )
        self.assertIn(f"{path}:5:28:", summary)

    def test_scoping_inputs_packages_and_exclude_pkgs(self):
        result, output, _ = self.run_wrapper(
            FIXTURES / "cross-package", fail_on_findings="true", packages="./source",
        )
        log = result.stdout + result.stderr
        self.assertEqual(result.returncode, 0, log)
        self.assertEqual(output, "finding-count=0\n", log)

        result, output, _ = self.run_wrapper(
            FIXTURES / "cross-package",
            fail_on_findings="true",
            exclude_pkgs="example.com/nilaway-action/cross/consumer",
        )
        log = result.stdout + result.stderr
        self.assertEqual(result.returncode, 0, log)
        self.assertEqual(output, "finding-count=0\n", log)

    def test_experimental_checks_find_issues_only_when_enabled(self):
        result, output, _ = self.run_wrapper(FIXTURES / "experimental", fail_on_findings="false")
        log = result.stdout + result.stderr
        self.assertEqual(result.returncode, 0, log)
        self.assertEqual(output, "finding-count=0\n", log)
        self.assertEqual(result.stdout, "", log)

        fixture = (FIXTURES / "experimental/experimental.go").as_posix()
        config_warning = "::warning title=Experimental NilAway checks enabled::"
        for flag, line in EXPERIMENTAL_FLAGS.items():
            with self.subTest(flag=flag):
                result, output, _ = self.run_wrapper(
                    FIXTURES / "experimental", fail_on_findings="false", experimental=flag,
                )
                log = result.stdout + result.stderr
                self.assertEqual(result.returncode, 0, log)
                self.assertEqual(output, "finding-count=1\n", log)
                self.assertEqual(result.stdout.count(config_warning), 1, log)
                self.assertTrue(result.stdout.splitlines()[0].endswith(f"%0A{flag}"), log)
                self.assertIn(
                    f"::warning title=NilAway,file={fixture},line={line},", result.stdout, log,
                )

    def test_broken_module_fails_during_scan_in_both_modes(self):
        for mode in ("true", "false"):
            with self.subTest(fail_on_findings=mode):
                result, output, _ = self.run_wrapper(FIXTURES / "broken", fail_on_findings=mode)
                log = result.stdout + result.stderr
                self.assertNotEqual(result.returncode, 0, log)
                self.assertEqual(output, "", log)
                self.assertIn("::error title=NilAway action failed::[Scan] ", result.stdout)
                self.assertIn("broken.go:3:", result.stdout)

    def test_unavailable_version_fails_during_install(self):
        # An empty file proxy makes the version lookup miss without using the network.
        with tempfile.TemporaryDirectory(ignore_cleanup_errors=True) as proxy:
            result, output, _ = self.run_wrapper(
                FIXTURES / "clean",
                fail_on_findings="false",
                version=MISSING_VERSION,
                go_env={
                    "GOPROXY": Path(proxy).resolve().as_uri(),
                    "GONOPROXY": "none",
                    "GOPRIVATE": "",
                },
            )

        log = result.stdout + result.stderr
        self.assertNotEqual(result.returncode, 0, log)
        self.assertEqual(output, "", log)
        self.assertIn("::error title=NilAway action failed::[Install] ", result.stdout)
        self.assertIn(MISSING_VERSION, result.stdout)


class HeadIntegrationTest(unittest.TestCase):
    """Verify the action wrapper stays compatible with cmd/nilaway built from HEAD."""

    @classmethod
    def setUpClass(cls):
        tmpdir = tempfile.TemporaryDirectory(ignore_cleanup_errors=True)
        cls.addClassCleanup(tmpdir.cleanup)
        base_env = {
            **os.environ, "GO111MODULE": "on", "CGO_ENABLED": "0", "GOWORK": "off",
            "GOFLAGS": " ", "GOEXPERIMENT": "none", "GOAMD64": "v1", "GOARM64": "v8.0",
        }
        host = subprocess.run(
            ["go", "env", "GOHOSTOS", "GOHOSTARCH"],
            cwd=WORKSPACE, env=base_env, capture_output=True, text=True, check=True,
        ).stdout.split()
        host_os, host_arch = host
        binary_name = "nilaway.exe" if host_os == "windows" else "nilaway"
        cls.head_binary = Path(tmpdir.name).resolve() / binary_name
        subprocess.run(
            ["go", "build", "-o", str(cls.head_binary), "./cmd/nilaway"],
            cwd=WORKSPACE,
            env={**base_env, "GOOS": host_os, "GOARCH": host_arch},
            check=True,
        )

    def run_with_head(
        self,
        working_dir,
        *,
        workspace=WORKSPACE,
        fail_on_findings="false",
        packages="./...",
        exclude_pkgs="",
        exclude_file_docstrings="",
        exclude_test_files="false",
        experimental=None,
    ):
        with tempfile.TemporaryDirectory(ignore_cleanup_errors=True) as temp:
            runner_temp = Path(temp).resolve()
            env, output, summary = build_action_env(
                workspace=workspace,
                runner_temp=runner_temp,
                working_dir=working_dir,
                fail_on_findings=fail_on_findings,
                packages=packages,
                exclude_pkgs=exclude_pkgs,
                exclude_file_docstrings=exclude_file_docstrings,
                exclude_test_files=exclude_test_files,
                experimental=experimental,
            )
            stdout = io.StringIO()
            with (
                patch.object(action, "install", return_value=self.head_binary),
                contextlib.redirect_stdout(stdout),
            ):
                status = action.run(env)

            return (
                status,
                stdout.getvalue(),
                output.read_text(encoding="utf-8") if output.exists() else "",
                summary.read_text(encoding="utf-8") if summary.exists() else "",
            )

    def test_head_clean_and_deduplicated_cross_package(self):
        status, log, output, _ = self.run_with_head(FIXTURES / "clean", fail_on_findings="true")
        self.assertEqual(status, 0, log)
        self.assertEqual(output, "finding-count=0\n", log)

        status, log, output, summary = self.run_with_head(
            FIXTURES / "cross-package", fail_on_findings="true",
        )
        self.assertEqual(status, 1, log)
        self.assertEqual(output, "finding-count=1\n", log)
        self.assertIn("consumer.go:5:28:", summary)

    def test_head_experimental_exclude_test_files_and_docstrings(self):
        for flag, line in EXPERIMENTAL_FLAGS.items():
            with self.subTest(flag=flag):
                status, log, output, _ = self.run_with_head(
                    FIXTURES / "experimental", fail_on_findings="false", experimental=flag,
                )
                self.assertEqual(status, 0, log)
                self.assertEqual(output, "finding-count=1\n", log)
                self.assertIn(f"line={line},", log)

        with tempfile.TemporaryDirectory(ignore_cleanup_errors=True) as repo_tmp:
            repo = Path(repo_tmp).resolve()
            subprocess.run(["git", "init", "-q", str(repo)], check=True)
            (repo / "go.mod").write_text(
                "module example.com/testonly\n\ngo 1.26.0\n", encoding="utf-8",
            )
            (repo / "prod.go").write_text(
                "package testonly\n\nfunc Ok() int { return 1 }\n", encoding="utf-8",
            )
            (repo / "gen.go").write_text(
                "// Code generated by tool. DO NOT EDIT.\n\n"
                "package testonly\n\nfunc Gen() int {\n\tvar p *int\n\treturn *p\n}\n",
                encoding="utf-8",
            )
            (repo / "prod_test.go").write_text(
                'package testonly\n\nimport "testing"\n\n'
                "func TestNil(t *testing.T) {\n\tvar p *int\n\t_ = *p\n}\n",
                encoding="utf-8",
            )

            status, log, output, _ = self.run_with_head(
                ".", workspace=repo, fail_on_findings="false",
            )
            self.assertEqual(status, 0, log)
            self.assertEqual(output, "finding-count=2\n", log)

            status, log, output, _ = self.run_with_head(
                ".",
                workspace=repo,
                fail_on_findings="false",
                exclude_test_files="true",
                exclude_file_docstrings="Code generated by",
            )
            self.assertEqual(status, 0, log)
            self.assertEqual(output, "finding-count=0\n", log)


if __name__ == "__main__":
    unittest.main()
