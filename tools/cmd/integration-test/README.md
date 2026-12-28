# NilAway Integration Tests

NilAway's unit tests use the [`analysistest`][analysistest] framework and the packages under
`testdata/src/go.uber.org` to exercise individual analysis behaviors. These tests are fast and
provide detailed coverage, but they do not fully represent how NilAway runs in a real project.

In particular, `analysistest` analyzes packages with its own test driver. Production drivers may
load packages, serialize and consume analysis facts, and report diagnostics differently. It is
also difficult for the unit-test framework to verify diagnostics reported for an upstream package
while analyzing a downstream package, which is important for testing NilAway's cross-package
inference.

The integration tests run NilAway through four drivers.

- The standalone NilAway binary
- `go vet` using the NilAway binary as its analysis tool
- A custom golangci-lint binary containing the NilAway module plugin
- Bazel with NilAway registered as a [rules_go nogo][nogo] analyzer

This verifies the end-to-end driver setup, cross-package fact propagation, and diagnostic
reporting in addition to the analysis logic covered by the unit tests.

`go vet` cannot report diagnostics in an imported package that NilAway discovers while
analyzing an importing package. Only the `go vet` driver excludes those expectations.

## How the tests work

The integration-test tool runs the following steps.

1. Collects the expected diagnostics from `// want` comments throughout
   `testdata/src/go.uber.org`.
2. Uses the [project package](project/) to copy the corpus and its stubs into separate Go
   modules in a shared temporary workspace.
3. Builds NilAway once for standalone and `go vet`, builds a custom golangci-lint binary
   with the NilAway plugin, and prepares the Bazel workspace.
4. Runs each driver over the same copy of the corpus.
5. Compares every reported diagnostic with the expectations, including multiple diagnostics on
   the same source line.
6. Removes the temporary workspace.

Because the temporary module is generated from the same corpus used by the unit tests, new
default-configuration test cases automatically receive both unit-test and integration-test
coverage.

## Running the tests

Run the integration tests from the repository root.

```shell
make integration-test
```

The tests require network access to download Bazelisk, Bazel, and other dependencies.

[analysistest]: https://pkg.go.dev/golang.org/x/tools/go/analysis/analysistest
[nogo]: https://github.com/bazel-contrib/rules_go/blob/v0.63.0/go/nogo.rst
