<h1 align="center">
  <img src="docs/assets/gopher.svg" width="148" alt="Go Gopher catching a nil"><br>
  NilAway
</h1>

<p align="center">Static analysis for nil panics in Go.</p>

<p align="center">
  <a href="https://codecov.io/gh/uber-go/nilaway"><img src="https://codecov.io/gh/uber-go/nilaway/branch/main/graph/badge.svg" alt="Coverage"></a>
  <a href="https://github.com/uber-go/nilaway/actions/workflows/ci.yml"><img src="https://github.com/uber-go/nilaway/actions/workflows/ci.yml/badge.svg" alt="CI build status"></a>
  <a href="https://app.codspeed.io/uber-go/nilaway?utm_source=badge"><img src="https://img.shields.io/endpoint?url=https://codspeed.io/badge.json" alt="CodSpeed"></a>
</p>

<p align="center">
  <a href="docs/index.md">Documentation</a> ·
  <a href="docs/configurations.md">Configuration</a> ·
  <a href="#contributing-and-support">Contributing</a>
</p>

NilAway traces `nil` values across functions and packages without requiring annotations.
When it finds a potential panic, it shows where the `nil` came from and where it’s used.

## Quick start

NilAway supports the [two most recent major Go releases](https://go.dev/doc/devel/release#policy).
Run these commands in a POSIX shell from the root of a single Go module:

```sh
go install go.uber.org/nilaway/cmd/nilaway@latest
nilaway -include-pkgs="$(go list -m)" ./...
```

> [!TIP]
> Without [`-include-pkgs`](docs/configurations.md#include-pkgs), NilAway also analyzes dependencies and the standard library.

<details>
<summary>Windows</summary>

Replace `example.com/shop` with the module path from your `go.mod`:

```powershell
nilaway -include-pkgs="example.com/shop" ./...
```

</details>

<details>
<summary>Multi-module workspaces (<code>go.work</code>)</summary>

`go list -m` prints one path per line. Pass the module paths as a comma-separated list.
For example, if `go.work` lists `./shop` and `./users`, run from the workspace root:

```sh
nilaway -include-pkgs="example.com/shop,example.com/users" ./shop/... ./users/...
```

</details>

<details>
<summary>JSON output</summary>

Use `-json` to save diagnostics and `-pretty-print=false` to leave out ANSI color codes:

```sh
nilaway -json -pretty-print=false -include-pkgs="$(go list -m)" ./... > results.json
```

With `-json`, findings alone won’t make the command fail. If you use this in CI, check
the report rather than relying on the exit code.

</details>

## What NilAway catches

Go’s [nilness analyzer](https://pkg.go.dev/golang.org/x/tools/go/analysis/passes/nilness)
checks one function at a time. NilAway also follows values from a function to its callers.

For example, `users.Lookup` can return `nil`, but the `shop` package reads
`users.Lookup(id).Name` without checking the result. NilAway points to both lines:

```text
users/users.go:7:10: literal `nil` returned from `Lookup()` in position 0
shop.go:14:21: result 0 of `Lookup()` accessed field `Name`
```

[See the Go code](docs/examples.md) or [read how NilAway works](https://www.uber.com/blog/nilaway-practical-nil-panic-detection-for-go/).

> [!WARNING]
> NilAway is under active development. It can flag safe code or miss a nil panic.
> Releases may include breaking changes.

## Integrations

For large projects, we recommend [golangci-lint](docs/integrations/golangci-lint.md) or
[Bazel (nogo)](docs/integrations/bazel.md). Both can reuse analysis results across builds.
The standalone `nilaway` binary starts from scratch each time.

You can also use [`nilaway.Analyzer`](https://pkg.go.dev/go.uber.org/nilaway#Analyzer) with your own
[go/analysis](https://pkg.go.dev/golang.org/x/tools/go/analysis) driver.

## Contributing and support

[![Slack](https://custom-icon-badges.demolab.com/badge/Slack-4A154B?logo=slack&logoColor=fff)][slack]

We’d love your help. If you’re new to NilAway, take a look at our
[good first issues](https://github.com/uber-go/nilaway/issues?q=is%3Aissue%20is%3Aopen%20label%3A%22good%20first%20issue%22)
or join us on [Slack][slack].

If NilAway reports a false positive or misses a panic, please [open an issue](https://github.com/uber-go/nilaway/issues/new/choose).
Include the command you ran and, if you can, a small Go program that reproduces the problem.

To build and test NilAway from the repository root:

```sh
make build
make test
```

If you’re fixing a bug, start with a test that reproduces it. See the
[development guide](docs/developing.md) and [contributing guidelines](CONTRIBUTING.md)
for more details. When you open a pull request, you’ll be asked to sign the
[Uber Contributor License Agreement](https://cla-assistant.io/uber-go/nilaway).

## License

Copyright 2023 Uber Technologies, Inc. Licensed under [Apache 2.0](LICENSE).

Mascot adapted from the [Go Gopher](https://go.dev/blog/gopher) by Renee French
([CC BY 4.0](https://creativecommons.org/licenses/by/4.0/)).

[slack]: https://join.slack.com/t/nilaway/shared_invite/zt-4a8vd1qcy-lEJ2Cv1hfQsHf_DffdovVA
