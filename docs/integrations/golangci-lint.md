# NilAway with golangci-lint

Build a custom golangci-lint binary using the [module plugin system](https://golangci-lint.run/docs/plugins/module-plugins/).
NilAway isn't bundled with golangci-lint. The module plugin system requires v1.57.0 or later.

## Build the binary

Create `.custom-gcl.yml` in your repository root. Set `version` to the golangci-lint release
that you want to build. This example uses the version in [NilAway’s CI](../../.golangci.version).

```yaml
version: v2.13.2
plugins:
  - module: go.uber.org/nilaway
    import: go.uber.org/nilaway/cmd/gclplugin
    version: latest
```

```sh
golangci-lint custom
```

This builds `./custom-gcl` by default. For reproducible CI builds, pin the NilAway version
and cache the binary using a hash of `.custom-gcl.yml`. If you use `latest`, expire the cache
periodically so you pick up new builds.

## Configure NilAway

Merge the following into `.golangci.yaml`. Replace `example.com/shop` with your module path.
Use [flag names](../configurations.md) as keys and strings as values, even for booleans.

```yaml
version: "2"
linters:
  enable:
    - nilaway
  settings:
    custom:
      nilaway:
        type: module
        description: Detect potential nil panics in Go.
        settings:
          include-pkgs: "example.com/shop"
```

<details>
<summary>Configuration for golangci-lint v1</summary>

If you built a v1 binary, use the v1 configuration format instead:

```yaml
linters:
  enable:
    - nilaway
linters-settings:
  custom:
    nilaway:
      type: module
      description: Detect potential nil panics in Go.
      settings:
        include-pkgs: "example.com/shop"
```

</details>

## Run the custom binary

Use the same arguments you would pass to `golangci-lint`:

```sh
./custom-gcl run ./...
```
