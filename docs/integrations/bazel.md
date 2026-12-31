# NilAway with Bazel and nogo

This setup assumes a working [rules_go](https://github.com/bazelbuild/rules_go) project with
[Gazelle](https://github.com/bazelbuild/bazel-gazelle) and a [nogo target](https://github.com/bazelbuild/rules_go/blob/master/go/nogo.rst).

## Add the dependency

Add `import _ "go.uber.org/nilaway"` to your `tools.go` file so `go mod tidy` retains
[the tool dependency](https://go.dev/wiki/Modules#how-can-i-track-tool-dependencies-for-a-module).
Then run:

```sh
go get go.uber.org/nilaway@latest
go mod tidy
```

If your `MODULE.bazel` already uses Gazelle’s `go_deps.from_file` to read this `go.mod`,
run `bazel mod tidy` to update the repository imports.
For legacy `WORKSPACE` projects, run `bazel run //:gazelle -- update-repos -from_file=go.mod` instead.

## Configure nogo

Add NilAway to the `deps` of your `nogo` target, usually in the top-level `BUILD.bazel`:

```diff
 nogo(
     name = "my_nogo",
     visibility = ["//visibility:public"],
     deps = [
+        "@org_uber_go_nilaway//:go_default_library",
     ],
     config = "config.json",
 )
```

For `rules_go` versions before 0.55.0, also add `"@org_uber_go_nilaway//config:go_default_library"` to `deps`.

In `config.json`, pass flags such as `include-pkgs` to `nilaway_config` and suppressions to
`nilaway`. See the [configuration example](../configurations.md#bazelnogo).

## Register the nogo target

If your target isn’t already registered, add it to the Go SDK configuration in your
root `MODULE.bazel`. Reuse the existing `go_sdk` extension if you have one:

```starlark
go_sdk = use_extension("@rules_go//go:extensions.bzl", "go_sdk")
go_sdk.nogo(nogo = "//:my_nogo")
```

For legacy `WORKSPACE` projects, use
[`go_register_nogo`](https://github.com/bazel-contrib/rules_go/blob/v0.63.0/go/nogo.rst#setup)
with `nogo = "@//:my_nogo"` instead.

## Run the build

A nogo error stops the build by default. Use `--keep_going` to continue building unaffected targets:

```sh
bazel build --keep_going //...
```
