# Upgrade paths

[Documentation](../README.md) · [Compatibility](../compatibility.md) · [Changelog](../../CHANGELOG.md)

## Choose a path

| Current SDK | Target | Steps |
| --- | --- | --- |
| v3 | v4.2.1 | [Update options, deletion calls and mocks](v3-to-v4.md) |
| v4 | v5.0.0 | [Migrate resource clients and test doubles](v4-to-v5.md) |
| v3 | v5.0.0 | Complete [v3 to v4](v3-to-v4.md), test, then follow [v4 to v5](v4-to-v5.md) |
| v5.0.0 | v5.1.0 | [Update the dependency and check server support](v5.0-to-v5.1.md) |

Coming from v3 or v4? Complete the major upgrades above, then follow
[v5.0.0 to v5.1.0](v5.0-to-v5.1.md).

## Migration checklist

1. Use Go 1.26.3 or later. Check your current SDK version in `go.mod` and
   run `go test ./...` to establish a baseline. Remove any temporary SDK
   replacement before testing published modules.
2. Follow the selected guide in your application module. Update imports in
   production code, tests and mock generation settings. Regenerate mocks.
3. Run `go mod tidy` and `go test ./...` after each major version change.
   Review the `go.mod` and `go.sum` diff and check for stale direct imports.
4. Verify reads and writes against a disposable zone on your target server.
   Check the [feature requirements](../compatibility.md#feature-availability)
   before enabling new functionality.
