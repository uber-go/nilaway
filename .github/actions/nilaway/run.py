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

"""Run NilAway and annotate its findings in GitHub Actions."""

import hashlib
import html
import json
import os
import re
import subprocess
import sys
import tempfile
from pathlib import Path


VERSION_FILE = Path(__file__).with_name("nilaway-version.txt")
EXACT_VERSION = re.compile(
    r"v(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)"
    r"(?:-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?(?:\+incompatible)?"
)
POSITION_WITH_COL = re.compile(r"(.+):([0-9]+):([0-9]+)")
POSITION_LINE_ONLY = re.compile(r"(.+):([0-9]+)")
INTERNAL_DIAGNOSTICS = ("INTERNAL PANIC:", "INTERNAL ERROR(s):")
EXPERIMENTAL_INPUTS = (
    "experimental-anonymous-function",
    "experimental-struct-init",
    "experimental-struct-init-v2",
)
REQUIRED_ENV_VARS = ("GITHUB_WORKSPACE", "RUNNER_TEMP", "GITHUB_OUTPUT")
DEFAULT_PATHEXT = ".EXE;.CMD;.BAT;.COM"
MAX_JSON_BYTES = 32 * 1024 * 1024
MAX_STDERR_TAIL_BYTES = 64 * 1024
MAX_MESSAGE_BYTES = 2048
MAX_ANNOTATIONS = 10
MAX_SUMMARY_BYTES = 1024 * 1024
MAX_COORD_VALUE = (1 << 31) - 1
MAX_COORD_DIGITS = len(str(MAX_COORD_VALUE))


class CheckError(Exception):
    """A failure that prevents a completed scan."""


def configure_stdio():
    for stream in (sys.stdout, sys.stderr):
        if hasattr(stream, "reconfigure"):
            stream.reconfigure(encoding="utf-8", errors="replace")


def sanitize_utf8(text):
    return text.encode("utf-8", errors="replace").decode("utf-8")


def boolean_input(env, name, *, default="false"):
    key = "NILAWAY_" + name.upper().replace("-", "_")
    value = env.get(key, default).strip().lower()
    if value not in ("true", "false"):
        raise CheckError(f"[Configuration] {name} must be true or false")

    return value == "true"


def packages_input(env):
    raw = env.get("NILAWAY_PACKAGES", "./...")
    if any(ord(c) < 32 and c not in ("\t", "\n", "\r") for c in raw):
        raise CheckError(
            "[Configuration] packages entries must not contain control characters"
        )
    patterns = raw.split()
    if not patterns:
        raise CheckError("[Configuration] packages must specify at least one Go package pattern")

    for pattern in patterns:
        if pattern.startswith("-") or any(ord(c) < 32 for c in pattern):
            raise CheckError(
                "[Configuration] packages entries must be Go package patterns, not flags"
            )

    return patterns


def exclude_pkgs_input(env):
    raw = env.get("NILAWAY_EXCLUDE_PKGS", "")
    if not raw.strip(" \t\r\n"):
        return ""

    items = []
    for raw_line in raw.split("\n"):
        line = raw_line.removesuffix("\r").strip(" \t")
        if not line:
            continue
        for part in line.split(","):
            item = part.strip(" \t")
            if not item or item.startswith("-") or any(c.isspace() or ord(c) < 32 for c in item):
                raise CheckError(
                    "[Configuration] exclude-pkgs must be a comma- or newline-separated "
                    "list of package prefixes"
                )
            items.append(item)

    return ",".join(items)


def exclude_file_docstrings_input(env):
    raw = env.get("NILAWAY_EXCLUDE_FILE_DOCSTRINGS", "")
    if not raw.strip(" \t\r\n"):
        return ""

    items = []
    for raw_line in raw.split("\n"):
        line = raw_line.removesuffix("\r").strip(" \t")
        if not line:
            continue
        for part in line.split(","):
            item = part.strip(" \t")
            if not item or any(ord(c) < 32 for c in item):
                raise CheckError(
                    "[Configuration] exclude-file-docstrings must be a comma- or "
                    "newline-separated list of non-empty docstrings"
                )
            items.append(item)

    return ",".join(items)


def escape(value, *, property_value=False):
    value = sanitize_utf8(value)
    value = value.replace("%", "%25").replace("\r", "%0D").replace("\n", "%0A")
    return value.replace(":", "%3A").replace(",", "%2C") if property_value else value


def bounded_escaped(text, *, limit=MAX_MESSAGE_BYTES):
    clean = sanitize_utf8(text)
    escaped = escape(clean)
    if len(escaped.encode("utf-8")) <= limit:
        return escaped

    suffix = "…"
    suffix_bytes = len(suffix.encode("utf-8"))
    if limit <= suffix_bytes:
        return ""

    budget = limit - suffix_bytes
    parts = []
    used = 0
    for ch in clean:
        piece = escape(ch)
        piece_bytes = len(piece.encode("utf-8"))
        if used + piece_bytes > budget:
            break
        parts.append(piece)
        used += piece_bytes

    return "".join(parts) + suffix


def emit(level, title, message, **position):
    attrs = {"title": title, **position}
    properties = ",".join(f"{k}={escape(v, property_value=True)}" for k, v in attrs.items())
    print(f"::{level} {properties}::{bounded_escaped(message)}")


def tail_utf8(text, limit, *, escaped=False):
    clean = sanitize_utf8(text)

    def char_bytes(s):
        return len(escape(s).encode("utf-8")) if escaped else len(s.encode("utf-8"))

    if char_bytes(clean) <= limit:
        return clean

    prefix = "…"
    prefix_bytes = len(prefix.encode("utf-8"))
    if limit <= prefix_bytes:
        return ""

    budget = limit - prefix_bytes
    kept = []
    used = 0
    for ch in reversed(clean):
        piece_bytes = char_bytes(ch)
        if used + piece_bytes > budget:
            break
        kept.append(ch)
        used += piece_bytes

    kept.reverse()
    return prefix + "".join(kept)


def stderr_detail(err, *, limit=MAX_MESSAGE_BYTES):
    size = err.seek(0, os.SEEK_END)
    if size == 0 or limit <= 0:
        return ""

    start = max(0, size - MAX_STDERR_TAIL_BYTES)
    err.seek(start)
    text = err.read().decode("utf-8", errors="replace")
    if start > 0 and "\n" in text:
        after_first = text.split("\n", 1)[1]
        if after_first.strip():
            text = after_first

    lines = text.splitlines()
    filtered = [line for line in lines if not line.startswith("go: downloading ")]
    detail = "\n".join(filtered).strip() or text.strip()
    return tail_utf8(detail, limit, escaped=True)


def path_directories(path_value, *, workspace=None):
    """Return absolute PATH directories outside workspace."""
    canonical_workspace = workspace.resolve() if workspace is not None else None
    directories = []
    for raw_entry in path_value.split(os.pathsep):
        entry = raw_entry.strip().strip('"') if os.name == "nt" else raw_entry
        if not entry or not entry.strip():
            continue
        directory = Path(entry)
        if not directory.is_absolute():
            continue
        if canonical_workspace is not None:
            try:
                resolved_dir = directory.resolve()
            except (OSError, RuntimeError):
                continue
            if resolved_dir.is_relative_to(canonical_workspace):
                continue
        directories.append(directory)
    return directories


def sanitize_path(path_value, *, workspace=None):
    """Drop empty, relative, and workspace-contained entries from PATH."""
    return os.pathsep.join(str(d) for d in path_directories(path_value, workspace=workspace))


def resolve_tool(name, env, *, workspace=None, stage="Configuration"):
    """Resolve a host tool strictly from absolute PATH directories outside workspace."""
    canonical_workspace = workspace.resolve() if workspace is not None else None
    path_value = env.get("PATH", "")
    if os.name == "nt":
        pathext = [ext.strip() for ext in env.get("PATHEXT", "").split(";") if ext.strip()]
        if not pathext:
            pathext = DEFAULT_PATHEXT.split(";")
        candidates = [f"{name}{ext}" for ext in pathext]
        if Path(name).suffix:
            candidates.insert(0, name)
    else:
        candidates = [name]

    for directory in path_directories(path_value, workspace=canonical_workspace):
        for candidate_name in candidates:
            candidate = directory / candidate_name
            try:
                if not candidate.is_file():
                    continue
                if os.name != "nt" and not os.access(candidate, os.X_OK):
                    continue
                resolved = candidate.resolve(strict=True)
                parent_resolved = candidate.parent.resolve(strict=True)
            except (OSError, RuntimeError):
                continue
            if canonical_workspace is not None and (
                resolved.is_relative_to(canonical_workspace)
                or parent_resolved.is_relative_to(canonical_workspace)
            ):
                continue
            return str(candidate)

    raise CheckError(f"[{stage}] Could not start {name}\nNot found on PATH")


def capture(args, *, stage, cwd, env, limit=MAX_JSON_BYTES, workspace=None):
    # Separate stdout from stderr and never pass subprocess output directly to the runner.
    cmd = list(args)
    if cmd and Path(cmd[0]).name == cmd[0]:
        cmd[0] = resolve_tool(cmd[0], env, workspace=workspace, stage=stage)

    with (
        tempfile.TemporaryFile(dir=env["RUNNER_TEMP"]) as out,
        tempfile.TemporaryFile(dir=env["RUNNER_TEMP"]) as err,
    ):
        try:
            result = subprocess.run(cmd, cwd=cwd, env=env, stdout=out, stderr=err, check=False)
        except OSError as exc:
            raise CheckError(f"[{stage}] Could not start {args[0]}\n{exc}") from exc

        if result.returncode:
            header = f"[{stage}] Exit status {result.returncode}"
            header_bytes = len(escape(header + "\n").encode("utf-8"))
            detail_limit = max(0, MAX_MESSAGE_BYTES - header_bytes)
            detail = stderr_detail(err, limit=detail_limit)
            raise CheckError(header + (f"\n{detail}" if detail else ""))

        out.seek(0)
        data = out.read(limit + 1)
        if len(data) > limit:
            raise CheckError(
                f"[{stage}] Output exceeds {limit} bytes. Scan less code or use a modular driver."
            )

        return data


def decode_object(data, stage):
    try:
        result = json.loads(data.decode("utf-8"))
    except (UnicodeError, ValueError, RecursionError) as exc:
        raise CheckError(f"[{stage}] Expected a JSON object\n{exc}") from exc

    if not isinstance(result, dict):
        raise CheckError(f"[{stage}] Expected a JSON object")

    return result


def module_root(workspace, directory, env):
    if "\x00" in directory:
        raise CheckError("[Configuration] working-directory must be within the checkout")

    path = Path(directory)
    if path.is_absolute() or bool(path.anchor):
        raise CheckError("[Configuration] working-directory must be within the checkout")

    current = workspace
    for part in path.parts:
        if part in ("", "."):
            continue
        current = current / part
        if current.is_symlink():
            raise CheckError("[Configuration] working-directory must not traverse symlinks")

    module = (workspace / path).resolve()
    if not module.is_relative_to(workspace):
        raise CheckError("[Configuration] working-directory must be within the checkout")

    gomod = module / "go.mod"
    if not gomod.is_file() or gomod.is_symlink():
        raise CheckError(
            "[Configuration] working-directory must contain a regular go.mod, not a symlink"
        )

    try:
        toplevel = capture(
            ["git", "rev-parse", "--show-toplevel"],
            stage="Configuration", cwd=module, env=env, workspace=workspace,
        )
    except CheckError as exc:
        header = "[Configuration] Check out the repository at GITHUB_WORKSPACE"
        detail = str(exc).removeprefix("[Configuration] ")
        detail_limit = max(0, MAX_MESSAGE_BYTES - len(escape(header + "\n").encode("utf-8")))
        bounded = tail_utf8(detail, detail_limit, escaped=True)
        raise CheckError(header + (f"\n{bounded}" if bounded else "")) from exc

    resolved = Path(os.fsdecode(toplevel).removesuffix("\n").removesuffix("\r")).resolve()
    if resolved != workspace:
        raise CheckError("[Configuration] Check out the repository at GITHUB_WORKSPACE")

    return module


def module_path(module, env, *, workspace=None):
    # The scan must use the same go.mod even when GOFLAGS includes -modfile.
    # Force GOWORK=off so go list -m -json returns a single JSON object.
    data = capture(
        ["go", "list", "-m", "-json"],
        stage="Configuration", cwd=module, env={**env, "GOWORK": "off"}, workspace=workspace,
    )
    result = decode_object(data, "Configuration")
    gomod = result.get("GoMod")
    try:
        same_gomod = isinstance(gomod, str) and Path(gomod).resolve(strict=True) == (
            module / "go.mod"
        )
    except (OSError, RuntimeError):
        same_gomod = False

    if result.get("Main") is not True or not same_gomod:
        raise CheckError(
            "[Configuration] Go must use the selected go.mod. Remove -modfile from GOFLAGS."
        )

    name = result.get("Path")
    if not isinstance(name, str) or not name.strip() or "," in name:
        raise CheckError("[Configuration] Expected a Go module path without commas")

    return name


def install(version, directory, env, *, workspace=None):
    # A space overrides flags saved by go env -w. An empty value does not.
    base_env = {
        **env,
        "GO111MODULE": "on",
        "GOFLAGS": " ",
        "GOEXPERIMENT": "none",
        "GOWORK": "off",
        "CGO_ENABLED": "0",
        "GOAMD64": "v1",
        "GOARM64": "v8.0",
        "PWD": str(directory),
    }
    raw_host = capture(
        ["go", "env", "GOHOSTOS", "GOHOSTARCH", "GOVERSION"],
        stage="Install", cwd=directory, env=base_env, workspace=workspace,
    )
    host = [os.fsdecode(line).strip() for line in raw_host.splitlines()]
    if len(host) != 3 or not all(host):
        raise CheckError("[Install] Could not determine the runner's Go toolchain and host")

    os_name, arch, go_version = host
    binary_name = "nilaway.exe" if os_name == "windows" else "nilaway"
    cache_key = hashlib.sha256(
        f"{version}\0{os_name}\0{arch}\0{go_version}\0{base_env['GOAMD64']}\0{base_env['GOARM64']}".encode("utf-8")
    ).hexdigest()[:16]
    cache_dir = Path(env["RUNNER_TEMP"]).resolve() / "nilaway-bin" / cache_key
    cached = cache_dir / binary_name
    if cached.is_file() and not cached.is_symlink():
        return cached

    bindir = directory / "bin"
    capture(
        ["go", "install", f"go.uber.org/nilaway/cmd/nilaway@{version}"],
        stage="Install", cwd=directory,
        env={**base_env, "GOBIN": str(bindir), "GOOS": os_name, "GOARCH": arch},
        workspace=workspace,
    )
    built = bindir / binary_name
    if built.is_file() and not built.is_symlink():
        try:
            cache_dir.mkdir(parents=True, exist_ok=True)
            os.replace(built, cached)
            return cached
        except OSError:
            if cached.is_file() and not cached.is_symlink():
                return cached

    return built


def parse_position(position):
    match = POSITION_WITH_COL.fullmatch(position)
    if match:
        filename, line_text, col_text = match.groups()
    else:
        match = POSITION_LINE_ONLY.fullmatch(position)
        if not match:
            return None
        filename, line_text = match.groups()
        col_text = None

    if len(line_text) > MAX_COORD_DIGITS or (
        col_text is not None and len(col_text) > MAX_COORD_DIGITS
    ):
        return None

    line = int(line_text)
    col = int(col_text) if col_text is not None else 0
    if not (1 <= line <= MAX_COORD_VALUE) or col > MAX_COORD_VALUE:
        return None

    return filename, line, (col if col >= 1 else None)


def finding_sort_key(finding):
    position, message = finding
    parsed = parse_position(position)
    if parsed is None:
        return (1, "", 0, 0, position, message)

    filename, line, col = parsed
    return (0, filename, line, col or 0, position, message)


def findings_from(data):
    findings = set()
    for analyzers in decode_object(data, "Scan").values():
        if not isinstance(analyzers, dict):
            raise CheckError("[Scan] Invalid JSON package result")

        for name, diagnostics in analyzers.items():
            if isinstance(diagnostics, dict) and isinstance(diagnostics.get("error"), str):
                raise CheckError(f"[Scan] {name} reported an error\n{diagnostics['error']}")

            if not isinstance(diagnostics, list):
                raise CheckError(f"[Scan] Invalid JSON result for {name}")

            for diagnostic in diagnostics:
                if not isinstance(diagnostic, dict) or not all(
                    isinstance(diagnostic.get(key), str) for key in ("posn", "message")
                ):
                    raise CheckError(f"[Scan] Invalid JSON diagnostic for {name}")

                if name == "nilaway":
                    message = diagnostic["message"]
                    if message.startswith(INTERNAL_DIAGNOSTICS):
                        raise CheckError(f"[Scan] {message}")

                    findings.add((diagnostic["posn"], message))

    return sorted(findings, key=finding_sort_key)


def resolve_workspace_file(filename, module, workspace, *, cache=None):
    if cache is not None and filename in cache:
        return cache[filename]

    resolved_rel = None
    try:
        path = (module / filename).resolve(strict=True)
        if path.is_relative_to(workspace) and path.is_file():
            resolved_rel = path.relative_to(workspace).as_posix()
    except (OSError, ValueError, RuntimeError):
        # Report findings without a file if the location cannot be resolved.
        pass

    if cache is not None:
        cache[filename] = resolved_rel
    return resolved_rel


def annotation_position(position, module, workspace, *, cache=None):
    parsed = parse_position(position)
    if parsed:
        filename, line, column = parsed
        rel = resolve_workspace_file(filename, module, workspace, cache=cache)
        if rel is not None:
            attrs = {"file": rel, "line": str(line)}
            if column is not None:
                attrs["col"] = str(column)
            return attrs

    return {}


def display_position(position, module, workspace, *, cache=None):
    attrs = annotation_position(position, module, workspace, cache=cache)
    if attrs:
        if "col" in attrs:
            return f"{attrs['file']}:{attrs['line']}:{attrs['col']}"
        return f"{attrs['file']}:{attrs['line']}"

    return position


def omission_notice(omitted, *, included):
    noun = "finding" if omitted == 1 else "findings"
    if included > 0:
        return (
            f"\n\n... ({omitted} more {noun} omitted to stay within the "
            "GitHub step summary size limit)"
        )
    return f"... ({omitted} {noun} omitted to stay within the GitHub step summary size limit)"


def format_summary_details(findings, *, module, workspace, budget, cache=None):
    count = len(findings)
    details_open = f"\n<details>\n<summary>All findings ({count})</summary>\n\n<pre><code>"
    details_close = "</code></pre>\n\n</details>\n"
    wrapper_bytes = len((details_open + details_close).encode("utf-8"))
    body_budget = budget - wrapper_bytes
    if body_budget <= 0:
        return ""

    if cache is None:
        cache = {}

    entries = []
    used = 0
    for index, (position, message) in enumerate(findings):
        pos = display_position(position, module, workspace, cache=cache)
        formatted = sanitize_utf8(f"{pos}: {message}")
        escaped = html.escape(formatted)
        separator = "\n\n" if entries else ""
        entry_text = separator + escaped
        entry_bytes = len(entry_text.encode("utf-8"))
        remaining_after = count - (index + 1)
        reserve_bytes = (
            len(omission_notice(remaining_after, included=index + 1).encode("utf-8"))
            if remaining_after > 0
            else 0
        )
        if used + entry_bytes + reserve_bytes <= body_budget:
            entries.append(entry_text)
            used += entry_bytes
        else:
            break

    omitted = count - len(entries)
    if omitted > 0:
        notice = omission_notice(omitted, included=len(entries))
        if used + len(notice.encode("utf-8")) <= body_budget:
            entries.append(notice)

    return details_open + "".join(entries) + details_close if entries else ""


def summary_lead(summary_path, existing_size):
    if existing_size == 0:
        return ""
    try:
        with open(summary_path, "rb") as existing:
            existing.seek(-1, os.SEEK_END)
            return "\n" if existing.read(1) == b"\n" else "\n\n"
    except OSError:
        return "\n\n"


def write_summary(findings, *, module, workspace, env, annotation_limit, cache=None):
    summary_env = env.get("GITHUB_STEP_SUMMARY", "").strip()
    if not summary_env:
        return

    summary_path = Path(summary_env)
    try:
        existing_size = summary_path.stat().st_size
    except FileNotFoundError:
        existing_size = 0

    budget = MAX_SUMMARY_BYTES - existing_size
    if budget <= 0:
        return

    count = len(findings)
    rel = module.relative_to(workspace).as_posix()
    safe_rel = "".join(" " if ord(c) < 32 else c for c in sanitize_utf8(rel))
    heading = (
        "## NilAway findings"
        if rel == "."
        else f"<h2>NilAway findings (<code>{html.escape(safe_rel)}</code>)</h2>"
    )
    lead = summary_lead(summary_path, existing_size)
    header = f"{lead}{heading}\n\n**{count}** total\n"
    if count > annotation_limit:
        remaining = count - annotation_limit
        header += f"\n{remaining} more not shown in inline annotations.\n"

    header_bytes = len(header.encode("utf-8"))
    if header_bytes > budget:
        return

    chunk = header
    if count > 0:
        chunk += format_summary_details(
            findings,
            module=module,
            workspace=workspace,
            budget=budget - header_bytes,
            cache=cache,
        )

    with open(summary_path, "a", encoding="utf-8", errors="replace", newline="\n") as summary:
        summary.write(chunk)


def report(
    findings,
    *,
    strict,
    module,
    workspace,
    env,
    annotation_limit=MAX_ANNOTATIONS,
    experimental=(),
):
    count = len(findings)
    with open(env["GITHUB_OUTPUT"], "a", encoding="utf-8", newline="\n") as output:
        print(f"finding-count={count}", file=output)

    path_cache = {}
    try:
        write_summary(
            findings,
            module=module,
            workspace=workspace,
            env=env,
            annotation_limit=annotation_limit,
            cache=path_cache,
        )
    except OSError as exc:
        emit("warning", "NilAway summary failed", f"Could not write job summary: {exc}")
        if not strict:
            annotation_limit = max(0, annotation_limit - 1)

    if experimental:
        emit(
            "warning", "Experimental NilAway checks enabled",
            "Experimental checks may produce false positives.\n" + ", ".join(experimental),
        )

    for position, message in findings[:annotation_limit]:
        emit(
            "error" if strict else "warning", "NilAway", message,
            **annotation_position(position, module, workspace, cache=path_cache),
        )

    return int(strict and count > 0)


def read_pinned_version():
    try:
        return VERSION_FILE.read_text(encoding="utf-8").strip()
    except (OSError, UnicodeDecodeError) as exc:
        raise CheckError(f"[Configuration] Could not read {VERSION_FILE.name}\n{exc}") from exc


def run(env):
    try:
        for key in REQUIRED_ENV_VARS:
            if not env.get(key, "").strip():
                raise CheckError(
                    f"[Configuration] Missing required GitHub Actions environment variable: {key}"
                )

        strict = boolean_input(env, "fail-on-findings", default="true")
        exclude_test_files = boolean_input(env, "exclude-test-files", default="false")
        experimental = [name for name in EXPERIMENTAL_INPUTS if boolean_input(env, name)]
        packages = packages_input(env)
        exclude_pkgs = exclude_pkgs_input(env)
        exclude_docstrings = exclude_file_docstrings_input(env)
        version = env.get("NILAWAY_VERSION", "").strip() or read_pinned_version()
        if not EXACT_VERSION.fullmatch(version):
            raise CheckError("[Configuration] nilaway-version must be an exact Go module version")

        workspace = Path(env["GITHUB_WORKSPACE"]).resolve(strict=True)
        safe_env = {**env, "PATH": sanitize_path(env.get("PATH", ""), workspace=workspace)}
        module = module_root(workspace, env.get("NILAWAY_WORKING_DIRECTORY", "."), safe_env)
        # Load the module without go.work or cgo (unless explicitly opted in via env) and without
        # an external package driver; pin PWD to the canonical module path for symlinked workspaces.
        go_env = {
            **safe_env,
            "PWD": str(module),
            "GO111MODULE": "on",
            "GOWORK": env.get("GOWORK", "").strip() or "off",
            "CGO_ENABLED": env.get("CGO_ENABLED", "").strip() or "0",
            "GOPACKAGESDRIVER": "off",
        }
        prefix = module_path(module, go_env, workspace=workspace)
        with tempfile.TemporaryDirectory(
            dir=env["RUNNER_TEMP"], prefix="nilaway-", ignore_cleanup_errors=True,
        ) as temp:
            binary = install(version, Path(temp), go_env, workspace=workspace)
            scan_args = [
                str(binary), "-json", "-pretty-print=false", f"-include-pkgs={prefix}",
            ]
            if exclude_pkgs:
                scan_args.append(f"-exclude-pkgs={exclude_pkgs}")
            if exclude_docstrings:
                scan_args.append(f"-exclude-file-docstrings={exclude_docstrings}")
            if exclude_test_files:
                scan_args.append("-exclude-test-files=true")
            scan_args.extend(f"-{name}=true" for name in experimental)
            scan_args.append("--")
            scan_args.extend(packages)

            data = capture(scan_args, stage="Scan", cwd=module, env=go_env, workspace=workspace)
            findings = findings_from(data)

        # In report-only mode the experimental warning shares the finding warning limit.
        limit = MAX_ANNOTATIONS - int(bool(experimental) and not strict)
        return report(
            findings, strict=strict, module=module, workspace=workspace, env=env,
            annotation_limit=limit, experimental=experimental,
        )
    except (CheckError, OSError, RuntimeError) as exc:
        emit("error", "NilAway action failed", str(exc))
        return 1


if __name__ == "__main__":
    configure_stdio()
    raise SystemExit(run(os.environ))
