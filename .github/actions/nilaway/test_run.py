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

"""Unit tests for the NilAway GitHub Action wrapper."""

import contextlib
import io
import json
import os
import stat
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import run as action


def encoded(tree):
    return json.dumps(tree).encode("utf-8")


def diagnostic(position="main.go:5:3", message="nil flow"):
    return {"posn": position, "message": message}


def try_symlink(link, target, *, target_is_directory=False):
    try:
        link.symlink_to(target, target_is_directory=target_is_directory)
    except OSError as exc:
        if getattr(exc, "winerror", None) == 1314:
            return False
        raise
    return True


def make_executable(path):
    path.write_text("#!/bin/sh\n", encoding="utf-8")
    if os.name != "nt":
        path.chmod(path.stat().st_mode | stat.S_IXUSR)


class ActionTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory(ignore_cleanup_errors=True)
        self.addCleanup(temp.cleanup)
        self.temp = Path(temp.name).resolve()
        self.workspace = self.temp / "workspace"
        self.workspace.mkdir()
        subprocess.run(["git", "init", "-q", str(self.workspace)], check=True)
        self.module = self.workspace / "nested module"
        self.module.mkdir()
        (self.module / "go.mod").write_text("module example.com/project\n", encoding="utf-8")
        (self.module / "main.go").touch()
        self.env = {
            **{k: v for k, v in os.environ.items() if not k.startswith("NILAWAY_")},
            "GITHUB_WORKSPACE": str(self.workspace),
            "RUNNER_TEMP": str(self.temp),
            "GITHUB_OUTPUT": str(self.temp / "output"),
            "GITHUB_STEP_SUMMARY": str(self.temp / "summary"),
            "NILAWAY_WORKING_DIRECTORY": self.module.name,
            "NILAWAY_FAIL_ON_FINDINGS": "true",
            "NILAWAY_VERSION": "",
        }
        self.env.pop("GOWORK", None)
        self.env.pop("CGO_ENABLED", None)

    def test_module_directory(self):
        (self.workspace / "go.mod").touch()
        (self.module / "package").mkdir()
        cases = [
            (".", self.workspace),
            (self.module.name, self.module),
            (f"{self.module.name}/package", None),  # Do not inherit a parent's go.mod.
            ("..", None),
            (str(self.module), None),
            ("missing", None),
            ("bad\x00dir", None),
        ]
        if os.name == "nt":
            cases.extend([("\\rooted", None), ("C:drive-relative", None)])
        if try_symlink(self.workspace / "outside", self.temp, target_is_directory=True):
            cases.append(("outside", None))
        if try_symlink(self.workspace / "inside-link", self.module, target_is_directory=True):
            cases.append(("inside-link", None))
        for directory, expected in cases:
            with self.subTest(directory=directory):
                if expected is None:
                    with self.assertRaisesRegex(action.CheckError, "Configuration"):
                        action.module_root(self.workspace, directory, self.env)
                else:
                    self.assertEqual(
                        action.module_root(self.workspace, directory, self.env), expected,
                    )

    def test_symlink_go_mod_is_rejected(self):
        gomod = self.module / "go.mod"
        gomod.rename(self.temp / "go.mod")
        if not try_symlink(gomod, self.temp / "go.mod"):
            self.skipTest("Symlink creation requires elevated privileges on this Windows host")
        with self.assertRaisesRegex(action.CheckError, "not a symlink"):
            action.module_root(self.workspace, self.module.name, self.env)

    def test_checkout_must_be_at_workspace_root(self):
        with self.assertRaisesRegex(action.CheckError, "at GITHUB_WORKSPACE"):
            action.module_root(self.temp, str(self.module.relative_to(self.temp)), self.env)
        subprocess.run(["git", "init", "-q", str(self.module)], check=True)
        with self.assertRaisesRegex(action.CheckError, "at GITHUB_WORKSPACE"):
            action.module_root(self.workspace, self.module.name, self.env)

    def test_module_root_handles_crlf_and_preserves_git_stderr(self):
        raw = os.fsencode(self.workspace) + b"\r\n"
        with patch.object(action, "capture", return_value=raw):
            self.assertEqual(
                action.module_root(self.workspace, self.module.name, self.env), self.module,
            )

        git_error = action.CheckError(
            "[Configuration] Exit status 128\nfatal: detected dubious ownership"
        )
        with patch.object(action, "capture", side_effect=git_error):
            with self.assertRaises(action.CheckError) as ctx:
                action.module_root(self.workspace, self.module.name, self.env)
        message = str(ctx.exception)
        self.assertIn("at GITHUB_WORKSPACE", message)
        self.assertIn("dubious ownership", message)
        self.assertEqual(message.count("[Configuration]"), 1)

    def test_resolve_tool_ignores_relative_path_and_workspace_binaries(self):
        safe_bin = self.temp / "safe bin"
        safe_bin.mkdir()
        tool_name = "mytool.exe" if os.name == "nt" else "mytool"
        safe_tool = safe_bin / tool_name
        make_executable(safe_tool)
        make_executable(self.workspace / tool_name)

        # Workspace entry and relative entries must be ignored in favor of safe_bin.
        path_entries = [".", "", str(self.workspace), str(self.module), str(safe_bin)]
        env = {**self.env, "PATH": os.pathsep.join(path_entries)}
        resolved = action.resolve_tool("mytool", env, workspace=self.workspace)
        self.assertEqual(Path(resolved), safe_tool)

        sanitized = action.sanitize_path(env["PATH"], workspace=self.workspace)
        self.assertEqual(sanitized, str(safe_bin))

        # If a tool exists only inside workspace or via relative PATH, refuse to execute it.
        unsafe_env = {**self.env, "PATH": os.pathsep.join([".", str(self.workspace)])}
        with self.assertRaisesRegex(action.CheckError, "Not found on PATH"):
            action.resolve_tool("mytool", unsafe_env, workspace=self.workspace)

        if os.name == "nt":
            # Windows quoted PATH entries and empty PATHEXT must still resolve host tools.
            quoted_env = {**self.env, "PATH": f'.;;"{safe_bin}"', "PATHEXT": ""}
            self.assertEqual(
                Path(action.resolve_tool("mytool", quoted_env, workspace=self.workspace)),
                safe_tool,
            )
            self.assertEqual(
                action.sanitize_path(quoted_env["PATH"], workspace=self.workspace),
                str(safe_bin),
            )
            empty_pathext_env = {**self.env, "PATH": str(safe_bin), "PATHEXT": ";;;"}
            self.assertEqual(
                Path(action.resolve_tool("mytool", empty_pathext_env, workspace=self.workspace)),
                safe_tool,
            )

    def test_resolve_tool_preserves_shim_argv0_and_blocks_workspace_symlinks(self):
        shim_bin = self.temp / "shim-bin"
        shim_bin.mkdir()
        target_bin = self.temp / "target-bin"
        target_bin.mkdir()
        tool_name = "mytool.exe" if os.name == "nt" else "mytool"
        real_binary = target_bin / ("snap.exe" if os.name == "nt" else "snap")
        make_executable(real_binary)
        workspace_binary = self.workspace / tool_name
        make_executable(workspace_binary)

        shim_path = shim_bin / tool_name
        if try_symlink(shim_path, real_binary):
            env = {**self.env, "PATH": str(shim_bin)}
            resolved = action.resolve_tool("mytool", env, workspace=self.workspace)
            self.assertEqual(Path(resolved), shim_path)
            self.assertNotEqual(Path(resolved), real_binary)

            evil_bin = self.temp / "evil-bin"
            evil_bin.mkdir()
            try_symlink(evil_bin / tool_name, workspace_binary)
            evil_env = {**self.env, "PATH": os.pathsep.join([str(evil_bin), str(shim_bin)])}
            self.assertEqual(
                Path(action.resolve_tool("mytool", evil_env, workspace=self.workspace)),
                shim_path,
            )

            link_dir = self.temp / "workspace-dir-link"
            if try_symlink(link_dir, self.workspace, target_is_directory=True):
                self.assertEqual(
                    action.sanitize_path(
                        os.pathsep.join([str(link_dir), str(shim_bin)]),
                        workspace=self.workspace,
                    ),
                    str(shim_bin),
                )
        else:
            # Verify shim argv[0] preservation and symlink-into-workspace rejection even on
            # non-elevated Windows hosts where OS symlink creation is disallowed.
            make_executable(shim_path)
            orig_resolve = Path.resolve

            def fake_resolve(path_self, strict=False):
                if path_self == shim_path:
                    return real_binary
                return orig_resolve(path_self, strict=strict)

            with patch.object(Path, "resolve", fake_resolve):
                resolved = action.resolve_tool(
                    "mytool", {**self.env, "PATH": str(shim_bin)}, workspace=self.workspace,
                )
            self.assertEqual(Path(resolved), shim_path)

            def fake_evil_resolve(path_self, strict=False):
                if path_self == shim_path:
                    return workspace_binary
                return orig_resolve(path_self, strict=strict)

            with patch.object(Path, "resolve", fake_evil_resolve):
                with self.assertRaisesRegex(action.CheckError, "Not found on PATH"):
                    action.resolve_tool(
                        "mytool", {**self.env, "PATH": str(shim_bin)}, workspace=self.workspace,
                    )

    def test_effective_module(self):
        for replacement, message in [
            ({"GoMod": str(self.temp / "alternate.mod")}, "Remove -modfile from GOFLAGS"),
            ({"GoMod": None}, "Remove -modfile from GOFLAGS"),
            ({"Main": False}, "Remove -modfile from GOFLAGS"),
            ({"Path": ""}, "Expected a Go module path"),
            ({"Path": "example.com/project,"}, "Expected a Go module path"),
        ]:
            with self.subTest(replacement=replacement):
                info = {
                    "Path": "example.com/project",
                    "Main": True,
                    "GoMod": str(self.module / "go.mod"),
                }
                payload = encoded({**info, **replacement})
                with patch.object(action, "capture", return_value=payload):
                    with self.assertRaisesRegex(action.CheckError, message):
                        action.module_path(self.module, self.env)

    def test_effective_module_accepts_symlinked_workspace_and_forces_gowork_off(self):
        link_workspace = self.temp / "workspace-link"
        if try_symlink(link_workspace, self.workspace, target_is_directory=True):
            symlinked_gomod = str(link_workspace / self.module.name / "go.mod")
        else:
            symlinked_gomod = str(self.module / "go.mod")

        info = {"Path": "example.com/project", "Main": True, "GoMod": symlinked_gomod}
        seen_env = {}

        def fake_capture(args, *, stage, cwd, env, **kwargs):
            seen_env.update(env)
            return encoded(info)

        with patch.object(action, "capture", side_effect=fake_capture):
            self.assertEqual(
                action.module_path(self.module, {**self.env, "GOWORK": "auto"}),
                "example.com/project",
            )
        self.assertEqual(seen_env["GOWORK"], "off")

    def test_install_sets_isolated_env_windows_exe_and_caches_binary(self):
        for idx, (host_output, expected_name) in enumerate([
            (b"linux\namd64\ngo1.26.0\n", "nilaway"),
            (b"windows\r\namd64\r\ngo1.26.0 X:rangefunc\r\n", "nilaway.exe"),
            (b"linux\namd64\ngo1.26.0 X:boringcrypto\n", "nilaway"),
            (b"linux\namd64\ndevel go1.27-abc123 Mon Nov 30 12:00:00 2026 +0000\n", "nilaway"),
        ]):
            with self.subTest(idx=idx, expected_name=expected_name):
                calls = []
                work_dir = self.temp / f"work-{idx}-{expected_name}"
                work_dir.mkdir()

                def fake_capture(args, *, stage, cwd, env, **kwargs):
                    calls.append((args, env))
                    if args[:2] == ["go", "env"]:
                        return host_output
                    bindir = Path(env["GOBIN"])
                    bindir.mkdir(parents=True, exist_ok=True)
                    (bindir / expected_name).write_bytes(b"binary")
                    return b""

                install_env = {
                    **self.env,
                    "CGO_ENABLED": "1",
                    "GOWORK": "auto",
                    "GOEXPERIMENT": "boringcrypto",
                    "GOAMD64": "v3",
                    "GOARM64": "v9.0",
                    "PWD": "/other",
                }
                with patch.object(action, "capture", side_effect=fake_capture):
                    first = action.install("v0.1.0", work_dir, install_env)
                    second = action.install("v0.1.0", work_dir, install_env)

                self.assertEqual(first.name, expected_name)
                self.assertEqual(first, second)
                # Second call reused the RUNNER_TEMP cache without calling go install again.
                self.assertEqual(len(calls), 3)
                self.assertEqual(calls[0][1]["GOEXPERIMENT"], "none")
                self.assertEqual(calls[1][1]["CGO_ENABLED"], "0")
                self.assertEqual(calls[1][1]["GOWORK"], "off")
                self.assertEqual(calls[1][1]["GOFLAGS"], " ")
                self.assertEqual(calls[1][1]["GOEXPERIMENT"], "none")
                self.assertEqual(calls[1][1]["GO111MODULE"], "on")
                self.assertEqual(calls[1][1]["GOAMD64"], "v1")
                self.assertEqual(calls[1][1]["GOARM64"], "v8.0")
                self.assertEqual(calls[1][1]["PWD"], str(work_dir))

        for bad_output in (b"linux\n", b"linux\namd64\n\n"):
            with self.subTest(bad_output=bad_output):
                with patch.object(action, "capture", return_value=bad_output):
                    with self.assertRaisesRegex(action.CheckError, "Could not determine"):
                        action.install("v0.1.0", self.temp, self.env)

    def test_capture_stderr_tail_survives_emit_and_handles_large_single_line(self):
        def capture(script, **kwargs):
            return action.capture(
                [sys.executable, "-c", script],
                cwd=self.module, env=self.env, stage="Test", **kwargs,
            )

        out = capture(
            "import sys; print('progress', file=sys.stderr); sys.stdout.buffer.write(b'{}\\n')"
        )
        self.assertEqual(out, b"{}\n")
        with self.assertRaisesRegex(action.CheckError, "Output exceeds 2 bytes"):
            capture("import sys; sys.stdout.buffer.write(b'{}\\n')", limit=2)
        with self.assertRaisesRegex(action.CheckError, r"(?s)Exit status 3.*dependency error"):
            capture("import sys; print('dependency error', file=sys.stderr); sys.exit(3)")
        with self.assertRaisesRegex(action.CheckError, r"^\[Test\] Exit status 4$"):
            capture("import sys; sys.exit(4)")
        with self.assertRaisesRegex(action.CheckError, "Could not start"):
            action.capture(["/nonexistent/nilaway"], cwd=self.module, env=self.env, stage="Test")

        # Download progress lines exceeding MAX_MESSAGE_BYTES must not hide the tail error.
        download_script = (
            "import sys\n"
            "for i in range(120):\n"
            "    print(f'go: downloading example.com/dep{i:03d} v1.2.{i}', file=sys.stderr)\n"
            "print('broken.go:9:4: undefined: missingSymbol', file=sys.stderr)\n"
            "sys.exit(2)\n"
        )
        with self.assertRaises(action.CheckError) as ctx:
            capture(download_script)
        self.assertIn("broken.go:9:4: undefined: missingSymbol", str(ctx.exception))
        self.assertNotIn("go: downloading", str(ctx.exception))

        # Large multi-line stderr tail must survive emit() even after \n -> %0A expansion!
        tail_script = (
            "import sys\n"
            "for i in range(200):\n"
            "    print(f'line-{i:03d}: ' + 'x' * 20, file=sys.stderr)\n"
            "print('FINAL_ROOT_CAUSE', file=sys.stderr)\n"
            "sys.exit(1)\n"
        )
        with self.assertRaises(action.CheckError) as ctx:
            capture(tail_script)
        emitted = io.StringIO()
        with contextlib.redirect_stdout(emitted):
            action.emit("error", "NilAway action failed", str(ctx.exception))
        emitted_msg = emitted.getvalue().rstrip("\n").split("::")[-1]
        self.assertIn("FINAL_ROOT_CAUSE", emitted_msg)
        self.assertLessEqual(len(emitted_msg.encode("utf-8")), action.MAX_MESSAGE_BYTES)

        # >64 KiB single-line stderr ending in \n must NOT be wiped to empty string.
        huge_single_line = io.BytesIO((b"E" * (action.MAX_STDERR_TAIL_BYTES + 1000)) + b"END\n")
        detail = action.stderr_detail(huge_single_line, limit=200)
        self.assertTrue(detail.endswith("END"))
        self.assertTrue(detail.startswith("…"))

        # Multi-byte UTF-8 tail boundary must stay valid UTF-8.
        utf8_buf = io.BytesIO(("💡" * 1000 + "TAIL").encode("utf-8"))
        utf8_detail = action.stderr_detail(utf8_buf, limit=40)
        self.assertTrue(utf8_detail.endswith("TAIL"))
        self.assertLessEqual(len(action.escape(utf8_detail).encode("utf-8")), 40)

        # If stderr contains only go: downloading lines, keep the tail instead of empty detail.
        only_download_script = (
            "import sys\n"
            "for i in range(80):\n"
            "    print(f'go: downloading example.com/dep{i:03d} v1.0.0', file=sys.stderr)\n"
            "sys.exit(1)\n"
        )
        with self.assertRaises(action.CheckError) as ctx:
            capture(only_download_script)
        self.assertIn("dep079", str(ctx.exception))

    def test_run_policy_and_fixed_arguments(self):
        info = encoded({
            "Path": "example.com/project",
            "Main": True,
            "GoMod": str(self.module / "go.mod"),
        })
        finding_tree = {"pkg": {"nilaway": [diagnostic()]}}
        prerequisite_error = {"pkg": {"prereq": {"error": "bad"}}}
        install_error = action.CheckError("[Install] Missing version")
        scan_error = action.CheckError("[Scan] Exit status 1")
        cases = [
            ("clean", "true", "", {}, 0, "0", None),
            ("strict", "true", "   ", finding_tree, 1, "1", "::error title=NilAway,file="),
            ("warn", " FALSE ", " v0.1.0 ", finding_tree, 0, "1", "::warning title=NilAway,file="),
            ("invalid JSON", "false", "", b"\xff", 1, None, "[Scan] Expected a JSON object"),
            (
                "prerequisite error", "false", "", prerequisite_error,
                1, None, "[Scan] prereq reported an error",
            ),
            ("install error", "false", "v1.2.3", install_error, 1, None, "[Install]"),
            ("scan error", "false", "", scan_error, 1, None, "[Scan]"),
        ]
        for prefix in ("INTERNAL PANIC:", "INTERNAL ERROR(s):"):
            for mode in ("true", "false"):
                for ordinary in ([], [diagnostic()]):
                    msg = f"{prefix}\nfailed"
                    tree = {"pkg": {"nilaway": [*ordinary, diagnostic(message=msg)]}}
                    name = f"{prefix} {mode} mixed={bool(ordinary)}"
                    cases.append((name, mode, "", tree, 1, None, f"[Scan] {prefix}"))
        for name, strict, version, result, status, count, log in cases:
            with self.subTest(name=name):
                out = Path(self.env["GITHUB_OUTPUT"])
                summary = Path(self.env["GITHUB_STEP_SUMMARY"])
                out.unlink(missing_ok=True)
                summary.unlink(missing_ok=True)
                run_env = {
                    **self.env, "NILAWAY_FAIL_ON_FINDINGS": strict, "NILAWAY_VERSION": version,
                    "GOOS": "linux", "GOARCH": "386", "GOAMD64": "v3", "GOARM64": "v9.0",
                    "GOFLAGS": "-tags=fixture",
                }
                calls = []

                def fake_capture(args, *, stage, cwd, env, **kwargs):
                    calls.append((args, stage, cwd, env))
                    if args[0] == "git":
                        return os.fsencode(self.workspace) + b"\n"

                    if args[:2] == ["go", "list"]:
                        return info

                    if args[:2] == ["go", "env"]:
                        return b"linux\namd64\ngo1.26.0\n"

                    if stage == "Install":
                        if name == "install error":
                            raise result
                        return b""

                    if isinstance(result, Exception):
                        raise result

                    return result if isinstance(result, bytes) else encoded(result)

                stdout = io.StringIO()
                with (
                    patch.object(action, "capture", side_effect=fake_capture),
                    contextlib.redirect_stdout(stdout),
                ):
                    self.assertEqual(action.run(run_env), status)
                if log is not None:
                    self.assertIn(log, stdout.getvalue())

                if count is None:
                    self.assertFalse(out.exists())
                    self.assertFalse(summary.exists())
                else:
                    self.assertEqual(out.read_text(encoding="utf-8"), f"finding-count={count}\n")
                    self.assertIn(f"**{count}** total", summary.read_text(encoding="utf-8"))

                args, _, cwd, install_env = calls[3]
                pin = version.strip() or action.VERSION_FILE.read_text(encoding="utf-8").strip()
                self.assertEqual(args, ["go", "install", f"go.uber.org/nilaway/cmd/nilaway@{pin}"])
                self.assertEqual(install_env["GOBIN"], str(cwd / "bin"))
                self.assertEqual(install_env["GOFLAGS"], " ")
                self.assertEqual(install_env["GOARCH"], "amd64")
                self.assertEqual(install_env["GOAMD64"], "v1")
                self.assertEqual(install_env["GOARM64"], "v8.0")
                self.assertEqual(install_env["CGO_ENABLED"], "0")
                if name == "install error":
                    self.assertEqual(len(calls), 4)
                else:
                    args, _, scan_cwd, scan_env = calls[4]
                    self.assertEqual(args, [
                        str(cwd / "bin/nilaway"), "-json", "-pretty-print=false",
                        "-include-pkgs=example.com/project", "--", "./...",
                    ])
                    self.assertEqual(scan_cwd, self.module)
                    self.assertEqual(scan_env["PWD"], str(self.module))
                    self.assertEqual(scan_env["GOARCH"], "386")
                    self.assertEqual(scan_env["GOAMD64"], "v3")
                    self.assertEqual(scan_env["GOARM64"], "v9.0")
                    self.assertEqual(scan_env["GOFLAGS"], "-tags=fixture")
                    self.assertEqual(scan_env["GOWORK"], "off")
                    self.assertEqual(scan_env["CGO_ENABLED"], "0")
                    self.assertEqual(scan_env["GOPACKAGESDRIVER"], "off")

    def test_scoping_inputs_and_explicit_gowork_and_cgo(self):
        info = encoded({
            "Path": "example.com/project",
            "Main": True,
            "GoMod": str(self.module / "go.mod"),
        })
        safe_bin = self.temp / "host-bin"
        safe_bin.mkdir()
        run_env = {
            **self.env,
            "PATH": os.pathsep.join([".", "", str(self.workspace), str(self.module), str(safe_bin)]),
            "NILAWAY_PACKAGES": "./pkg/...\r\n./cmd/app",
            "NILAWAY_EXCLUDE_PKGS": (
                "example.com/project/gen\r\nexample.com/project/mock, example.com/project/v2"
            ),
            "NILAWAY_EXCLUDE_FILE_DOCSTRINGS": "@generated\r\nCode generated by, Autogenerated by",
            "NILAWAY_EXCLUDE_TEST_FILES": "true",
            "GOWORK": "auto",
            "CGO_ENABLED": "1",
        }
        calls = []

        def fake_capture(args, *, stage, cwd, env, **kwargs):
            calls.append((args, stage, env))
            if args[0] == "git":
                return os.fsencode(self.workspace) + b"\n"
            if args[:2] == ["go", "list"]:
                return info
            if args[:2] == ["go", "env"]:
                return b"linux\namd64\ngo1.26.0\n"
            if stage == "Install":
                return b""
            return b"{}"

        stdout = io.StringIO()
        with (
            patch.object(action, "capture", side_effect=fake_capture),
            contextlib.redirect_stdout(stdout),
        ):
            self.assertEqual(action.run(run_env), 0)

        # Every subprocess (git, go list, go env, go install, nilaway) gets the sanitized PATH.
        self.assertEqual(len(calls), 5)
        for args, stage, call_env in calls:
            with self.subTest(stage=stage, cmd=args[0]):
                self.assertEqual(call_env["PATH"], str(safe_bin))

        scan_args, _, scan_env = calls[4]
        self.assertEqual(scan_args[1:], [
            "-json",
            "-pretty-print=false",
            "-include-pkgs=example.com/project",
            "-exclude-pkgs=example.com/project/gen,example.com/project/mock,example.com/project/v2",
            "-exclude-file-docstrings=@generated,Code generated by,Autogenerated by",
            "-exclude-test-files=true",
            "--",
            "./pkg/...",
            "./cmd/app",
        ])
        self.assertEqual(calls[1][2]["GOWORK"], "off")
        self.assertEqual(calls[3][2]["GOWORK"], "off")
        self.assertEqual(calls[3][2]["CGO_ENABLED"], "0")
        self.assertEqual(scan_env["GOWORK"], "auto")
        self.assertEqual(scan_env["CGO_ENABLED"], "1")

    def test_invalid_inputs_and_missing_env_stop_before_subprocesses(self):
        for key, value in [
            ("NILAWAY_VERSION", "latest"),
            ("NILAWAY_VERSION", "main"),
            ("NILAWAY_VERSION", "v1.0.0\n::warning::unexpected"),
            ("NILAWAY_FAIL_ON_FINDINGS", "yes"),
            ("NILAWAY_EXCLUDE_TEST_FILES", "yes"),
            ("NILAWAY_PACKAGES", ""),
            ("NILAWAY_PACKAGES", "   "),
            ("NILAWAY_PACKAGES", "./... -json=false"),
            ("NILAWAY_PACKAGES", "-cpuprofile=out"),
            ("NILAWAY_PACKAGES", "./pkg\x00bad"),
            ("NILAWAY_PACKAGES", "./pkg\x0b./cmd"),
            ("NILAWAY_PACKAGES", "./pkg\x0c"),
            ("NILAWAY_PACKAGES", "./pkg\x1b[31m"),
            ("NILAWAY_EXCLUDE_PKGS", "a,,b"),
            ("NILAWAY_EXCLUDE_PKGS", "a,"),
            ("NILAWAY_EXCLUDE_PKGS", "-bad"),
            ("NILAWAY_EXCLUDE_PKGS", "example.com/a b"),
            ("NILAWAY_EXCLUDE_PKGS", "example.com/a\x0bexample.com/b"),
            ("NILAWAY_EXCLUDE_PKGS", "example.com/a\x0c"),
            ("NILAWAY_EXCLUDE_PKGS", "\x1c"),
            ("NILAWAY_EXCLUDE_FILE_DOCSTRINGS", "a,,b"),
            ("NILAWAY_EXCLUDE_FILE_DOCSTRINGS", "@generated,"),
            ("NILAWAY_EXCLUDE_FILE_DOCSTRINGS", "@gen\x00bad"),
            ("NILAWAY_EXCLUDE_FILE_DOCSTRINGS", "@generated\x0b@other"),
            ("NILAWAY_EXCLUDE_FILE_DOCSTRINGS", "@generated\x0c"),
            ("NILAWAY_EXCLUDE_FILE_DOCSTRINGS", "\x1d"),
            ("NILAWAY_EXPERIMENTAL_STRUCT_INIT", ""),
            ("NILAWAY_EXPERIMENTAL_STRUCT_INIT_V2", "true -json=false"),
            ("NILAWAY_EXPERIMENTAL_ANONYMOUS_FUNCTION", "yes"),
        ]:
            with self.subTest(key=key, value=value):
                stdout = io.StringIO()
                with (
                    patch.object(action, "capture") as mock_capture,
                    contextlib.redirect_stdout(stdout),
                ):
                    self.assertEqual(action.run({**self.env, key: value}), 1)
                mock_capture.assert_not_called()
                self.assertIn("[Configuration]", stdout.getvalue())
                self.assertNotIn("::warning", stdout.getvalue())

        for required in action.REQUIRED_ENV_VARS:
            with self.subTest(missing=required):
                missing_env = dict(self.env)
                missing_env.pop(required)
                stdout = io.StringIO()
                with (
                    patch.object(action, "capture") as mock_capture,
                    contextlib.redirect_stdout(stdout),
                ):
                    self.assertEqual(action.run(missing_env), 1)
                mock_capture.assert_not_called()
                self.assertIn(
                    f"Missing required GitHub Actions environment variable: {required}",
                    stdout.getvalue(),
                )

    def test_experimental_warning_emits_only_after_successful_scan(self):
        count = action.MAX_ANNOTATIONS + 2
        data = encoded({
            "pkg": {"nilaway": [diagnostic(f"main.go:{i + 1}:1") for i in range(count)]}
        })
        warning = "::warning title=Experimental NilAway checks enabled::"
        for name, mode, input_value, response, status, expected_count, shown in [
            ("false", "false", " FaLsE ", data, 0, count, 10),
            ("clean", "false", " TrUe ", b"{}", 0, 0, 0),
            ("report only", "false", "true", data, 0, count, 9),
            ("strict", "true", "true", data, 1, count, 10),
            ("unsupported flag", "false", "true", None, 1, None, 0),
            ("strict unsupported flag", "true", "true", None, 1, None, 0),
            ("failed install", "false", "true", None, 1, None, 0),
        ]:
            with self.subTest(name=name):
                out = Path(self.env["GITHUB_OUTPUT"])
                summary = Path(self.env["GITHUB_STEP_SUMMARY"])
                out.unlink(missing_ok=True)
                summary.unlink(missing_ok=True)
                run_env = {
                    **self.env, "NILAWAY_FAIL_ON_FINDINGS": mode,
                    "NILAWAY_EXPERIMENTAL_ANONYMOUS_FUNCTION": input_value,
                    "NILAWAY_EXPERIMENTAL_STRUCT_INIT": "false",
                    "NILAWAY_EXPERIMENTAL_STRUCT_INIT_V2": input_value,
                }
                stdout = io.StringIO()
                enabled = name != "false"
                binary = self.temp / "nilaway"

                def fake_install(version, directory, _env, **kwargs):
                    self.assertNotIn(warning, stdout.getvalue())
                    if name == "failed install":
                        raise action.CheckError("[Install] Failed")
                    return binary

                def fake_scan(args, **kwargs):
                    self.assertEqual(args[0], str(binary))
                    self.assertEqual(args[-2:], ["--", "./..."])
                    self.assertNotIn(warning, stdout.getvalue())
                    flags = {"-json", "-pretty-print=false", "-include-pkgs=example.com/project"}
                    if enabled:
                        flags.update({
                            "-experimental-anonymous-function=true",
                            "-experimental-struct-init-v2=true",
                        })

                    self.assertCountEqual(args[1:-2], flags)
                    if response is None:
                        raise action.CheckError("[Scan] Flag is not defined")
                    return response

                with (
                    patch.object(action, "module_root", return_value=self.module),
                    patch.object(action, "module_path", return_value="example.com/project"),
                    patch.object(action, "install", side_effect=fake_install),
                    patch.object(action, "capture", side_effect=fake_scan) as mock_capture,
                    contextlib.redirect_stdout(stdout),
                ):
                    self.assertEqual(action.run(run_env), status)

                log = stdout.getvalue()
                if name == "failed install":
                    mock_capture.assert_not_called()

                warn = enabled and expected_count is not None
                self.assertEqual(log.count(warning), int(warn))
                if warn:
                    self.assertIn(
                        "\n" + warning + "Experimental checks may produce false positives.%0A"
                        "experimental-anonymous-function, experimental-struct-init-v2\n",
                        "\n" + log,
                    )

                severity = "error" if mode == "true" else "warning"
                self.assertEqual(log.count(f"::{severity} title=NilAway,file="), shown)
                if expected_count is None:
                    self.assertFalse(out.exists())
                    self.assertIn("[Install]" if name == "failed install" else "[Scan]", log)
                else:
                    self.assertEqual(
                        out.read_text(encoding="utf-8"), f"finding-count={expected_count}\n",
                    )
                    if shown < expected_count:
                        self.assertIn(
                            f"{expected_count - shown} more not shown in inline annotations.",
                            summary.read_text(encoding="utf-8"),
                        )

    def test_json_shape_deduplication_and_numeric_order(self):
        for payload in (
            b"", b"{oops", b"[]", b'{"pkg":[]}', b'{"pkg":{"nilaway":{}}}',
            b'{"pkg":{"nilaway":[{"message":"missing posn"}]}}',
        ):
            with (
                self.subTest(payload=payload),
                self.assertRaisesRegex(action.CheckError, r"\[Scan\]"),
            ):
                action.findings_from(payload)

        # Duplicate findings from internal test package variants are deduplicated,
        # and lines/columns are ordered numerically rather than lexicographically.
        payload = encoded({
            "example.com/p [example.com/p.test]": {
                "nilaway": [
                    diagnostic("s.go:10:1", "line ten"),
                    diagnostic("s.go:2:9", "line two col nine"),
                ],
            },
            "example.com/p": {
                "other": [diagnostic()],
                "nilaway": [
                    diagnostic("s.go:2:10", "line two col ten"),
                    diagnostic("s.go:2:9", "line two col nine"),
                    diagnostic("s.go:2", "line two no col"),
                    diagnostic("a.go:1:1", "first"),
                    diagnostic("-", "unlocated"),
                ],
            },
        })
        self.assertEqual(action.findings_from(payload), [
            ("a.go:1:1", "first"),
            ("s.go:2", "line two no col"),
            ("s.go:2:9", "line two col nine"),
            ("s.go:2:10", "line two col ten"),
            ("s.go:10:1", "line ten"),
            ("-", "unlocated"),
        ])

    def test_annotation_location_and_escaping(self):
        name = "comma,colon:%.go" if os.name != "nt" else "comma,%.go"
        file = self.module / name
        file.touch()
        external = self.temp / "external.go"
        external.touch()

        huge_digits = "9" * 5000
        over_max = action.MAX_COORD_VALUE + 1
        invalid_positions = [
            "-", "main.go:0:4", "main.go:0", f"main.go:{over_max}:1", f"main.go:1:{over_max}",
            f"main.go:{over_max}", f"main.go:{huge_digits}:1", f"main.go:1:{huge_digits}",
            f"main.go:{huge_digits}", "nonexistent.go:1:1", f"{external}:2:1",
        ]
        if try_symlink(self.module / "linked.go", external):
            invalid_positions.append("linked.go:1:1")
        for position in invalid_positions:
            with self.subTest(position=position):
                self.assertEqual(
                    action.annotation_position(position, self.module, self.workspace), {},
                )

        # Column-less file:line (e.g. //line directives in templ) and col==0 preserve file & line.
        for pos_text in (f"{file.name}:12", f"{file.name}:12:0"):
            with self.subTest(pos_text=pos_text):
                self.assertEqual(
                    action.annotation_position(pos_text, self.module, self.workspace),
                    {"file": f"nested module/{name}", "line": "12"},
                )

        max_coord = str(action.MAX_COORD_VALUE)
        self.assertEqual(
            action.annotation_position(
                f"{file.name}:{max_coord}:{max_coord}", self.module, self.workspace,
            ),
            {"file": f"nested module/{name}", "line": max_coord, "col": max_coord},
        )

        expected_file = action.escape(f"nested module/{name}", property_value=True)
        for location in (file.name, str(file)):
            with self.subTest(location=location):
                pos = action.annotation_position(f"{location}:5:3", self.module, self.workspace)
                stdout = io.StringIO()
                with contextlib.redirect_stdout(stdout):
                    action.emit("warning", "NilAway", "100%\r\n::error::not a command", **pos)
                self.assertEqual(
                    stdout.getvalue(),
                    f"::warning title=NilAway,file={expected_file},line=5,col=3"
                    "::100%25%0D%0A::error::not a command\n",
                )

        # Explicitly verify colon property escaping and surrogate sanitization on all platforms.
        self.assertEqual(
            action.escape("comma,colon:%.go", property_value=True),
            "comma%2Ccolon%3A%25.go",
        )
        self.assertEqual(action.bounded_escaped("bad\udcc0text"), "bad?text")

    def test_display_limits_and_summary_details_escaping_and_cap(self):
        stdout = io.StringIO()
        count = action.MAX_ANNOTATIONS + 2
        findings = [
            (
                f"main.go:{i + 1}:1",
                f"finding #{i + 1} <script>alert(1)</script> [x](https://evil) " + "💡" * 800,
            )
            for i in range(count)
        ]
        summary_path = Path(self.env["GITHUB_STEP_SUMMARY"])
        summary_path.write_text("Prior step summary", encoding="utf-8")

        with contextlib.redirect_stdout(stdout):
            status = action.report(
                findings,
                strict=True, module=self.module, workspace=self.workspace, env=self.env,
            )
        self.assertEqual(status, 1)
        lines = stdout.getvalue().splitlines()
        self.assertEqual(len(lines), action.MAX_ANNOTATIONS)
        self.assertIn("…", lines[0])
        kept = lines[0].split("::")[-1]
        self.assertLessEqual(len(kept.encode("utf-8")), action.MAX_MESSAGE_BYTES)

        raw_bytes = summary_path.read_bytes()
        self.assertNotIn(b"\r\n", raw_bytes)
        summary_text = raw_bytes.decode("utf-8")
        # Existing summary without trailing newline gets a blank line (\n\n) before heading.
        self.assertIn(
            "Prior step summary\n\n<h2>NilAway findings (<code>nested module</code>)</h2>\n",
            summary_text,
        )
        self.assertIn(f"**{count}** total", summary_text)
        self.assertIn("2 more not shown in inline annotations.", summary_text)
        self.assertIn("<details>\n<summary>All findings (12)</summary>", summary_text)
        self.assertIn("nested module/main.go:11:1: finding #11", summary_text)
        self.assertIn("nested module/main.go:12:1: finding #12", summary_text)
        self.assertNotIn("<script>", summary_text)
        self.assertIn("&lt;script&gt;alert(1)&lt;/script&gt;", summary_text)
        self.assertEqual(
            Path(self.env["GITHUB_OUTPUT"]).read_bytes(), f"finding-count={count}\n".encode(),
        )

    def test_root_module_summary_heading_and_summary_io_failure_isolation(self):
        summary_path = Path(self.env["GITHUB_STEP_SUMMARY"])
        with contextlib.redirect_stdout(io.StringIO()):
            action.report(
                [], strict=False, module=self.workspace, workspace=self.workspace, env=self.env,
            )
        root_summary = summary_path.read_text(encoding="utf-8")
        self.assertTrue(root_summary.startswith("## NilAway findings\n"))

        # Summary write OSError must NOT drop GITHUB_OUTPUT or finding annotations,
        # and in report-only mode its warning shares the MAX_ANNOTATIONS warning budget.
        many_findings = [(f"main.go:{i + 1}:1", f"nil flow {i}") for i in range(12)]
        bad_summary_env = {**self.env, "GITHUB_STEP_SUMMARY": str(self.temp)}  # directory, not file
        for strict, experimental, limit, expected_findings in [
            (True, (), action.MAX_ANNOTATIONS, 10),
            (False, (), action.MAX_ANNOTATIONS, 9),
            (False, ("experimental-struct-init",), action.MAX_ANNOTATIONS - 1, 8),
        ]:
            with self.subTest(strict=strict, experimental=experimental):
                out = Path(self.env["GITHUB_OUTPUT"])
                out.unlink(missing_ok=True)
                stdout = io.StringIO()
                with contextlib.redirect_stdout(stdout):
                    status = action.report(
                        many_findings,
                        strict=strict,
                        module=self.module,
                        workspace=self.workspace,
                        env=bad_summary_env,
                        annotation_limit=limit,
                        experimental=experimental,
                    )
                self.assertEqual(status, int(strict))
                self.assertEqual(out.read_text(encoding="utf-8"), "finding-count=12\n")
                log = stdout.getvalue()
                self.assertIn("::warning title=NilAway summary failed::", log)
                severity = "error" if strict else "warning"
                self.assertEqual(log.count(f"::{severity} title=NilAway,file="), expected_findings)
                if not strict:
                    self.assertEqual(log.count("::warning "), action.MAX_ANNOTATIONS)

    def test_report_caches_filename_resolution_across_summary_and_annotations(self):
        findings = [(f"main.go:{i + 1}:1", f"nil flow {i}") for i in range(15)]
        orig_resolve = Path.resolve
        resolve_calls = 0

        def counting_resolve(path_self, strict=False):
            nonlocal resolve_calls
            if strict and path_self == self.module / "main.go":
                resolve_calls += 1
            return orig_resolve(path_self, strict=strict)

        with (
            patch.object(Path, "resolve", counting_resolve),
            contextlib.redirect_stdout(io.StringIO()),
        ):
            action.report(
                findings,
                strict=False, module=self.module, workspace=self.workspace, env=self.env,
            )
        self.assertEqual(resolve_calls, 1)

    def test_escaped_message_bound_holds_with_many_newlines(self):
        stdout = io.StringIO()
        with contextlib.redirect_stdout(stdout):
            action.emit("error", "NilAway", "\n" * action.MAX_MESSAGE_BYTES)
        kept = stdout.getvalue().rstrip("\n").split("::")[-1]
        self.assertLessEqual(len(kept.encode("utf-8")), action.MAX_MESSAGE_BYTES)
        self.assertTrue(kept.endswith("…"))
        self.assertFalse(kept[:-1].endswith("%"))
        self.assertFalse(kept[:-1].endswith("%0"))

    def test_summary_respects_1mib_cap_lf_newlines_and_omission_wording(self):
        # Unset GITHUB_STEP_SUMMARY is tolerated cleanly.
        env_no_summary = dict(self.env)
        env_no_summary.pop("GITHUB_STEP_SUMMARY")
        with contextlib.redirect_stdout(io.StringIO()):
            status = action.report(
                [("main.go:1:1", "nil flow")],
                strict=False, module=self.module, workspace=self.workspace, env=env_no_summary,
            )
        self.assertEqual(status, 0)

        # Dense multi-line findings near 1 MiB must never exceed MAX_SUMMARY_BYTES even on Windows.
        summary_path = Path(self.env["GITHUB_STEP_SUMMARY"])
        prefill = "a" * (action.MAX_SUMMARY_BYTES - 900) + "\n"
        summary_path.write_bytes(prefill.encode("utf-8"))
        multiline_findings = [(f"main.go:{i + 1}:1", "line1\nline2\nline3") for i in range(40)]
        with contextlib.redirect_stdout(io.StringIO()):
            action.report(
                multiline_findings,
                strict=False, module=self.module, workspace=self.workspace, env=self.env,
            )
        final_bytes = summary_path.read_bytes()
        self.assertLessEqual(len(final_bytes), action.MAX_SUMMARY_BYTES)
        self.assertNotIn(b"\r\n", final_bytes)
        self.assertIn(
            "more findings omitted to stay within the GitHub step summary size limit",
            final_bytes.decode("utf-8"),
        )

        # Singular and zero-included omission notices use accurate phrasing.
        self.assertIn("1 more finding omitted", action.omission_notice(1, included=3))
        self.assertIn("1 finding omitted", action.omission_notice(1, included=0))
        self.assertNotIn("more", action.omission_notice(1, included=0))
        self.assertIn("5 findings omitted", action.omission_notice(5, included=0))

        # Single huge finding that cannot fit emits zero-included omission notice without overflow.
        summary_path.write_bytes(("b" * (action.MAX_SUMMARY_BYTES - 500) + "\n").encode("utf-8"))
        with contextlib.redirect_stdout(io.StringIO()):
            action.report(
                [("main.go:1:1", "x" * 2000)],
                strict=False, module=self.module, workspace=self.workspace, env=self.env,
            )
        final_bytes = summary_path.read_bytes()
        self.assertLessEqual(len(final_bytes), action.MAX_SUMMARY_BYTES)
        self.assertIn("1 finding omitted", final_bytes.decode("utf-8"))

        # Already-full summary file is left untouched.
        summary_path.write_bytes(b"c" * action.MAX_SUMMARY_BYTES)
        with contextlib.redirect_stdout(io.StringIO()):
            action.report(
                [("main.go:1:1", "nil")],
                strict=False, module=self.module, workspace=self.workspace, env=self.env,
            )
        self.assertEqual(len(summary_path.read_bytes()), action.MAX_SUMMARY_BYTES)

    def test_isolated_subprocess_handles_non_ascii_stdout(self):
        action_dir = str(Path(action.__file__).parent)
        script = (
            "import sys\n"
            f"sys.path.insert(0, {action_dir!r})\n"
            "import run\n"
            "run.configure_stdio()\n"
            "run.emit('warning', 'NilAway', 'emoji 💡 ellipsis … greek αβγ')\n"
        )
        result = subprocess.run(
            [sys.executable, "-I", "-X", "utf8", "-c", script],
            cwd=str(self.temp),
            capture_output=True, encoding="utf-8", check=False,
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("emoji 💡 ellipsis … greek αβγ", result.stdout)


if __name__ == "__main__":
    unittest.main()
