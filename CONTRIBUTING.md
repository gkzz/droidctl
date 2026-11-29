# Contributing

Read the [architecture and specifications](docs/README.md) before changing CLI behavior. Keep pull requests focused and update the relevant specification when a change affects observable behavior.

## Build and test environments

Use Go 1.27.4 or newer. CI builds the bootstrap and runs unit tests, CLI integration tests, and vet on GitHub-hosted Linux (`ubuntu-24.04`), macOS (`macos-15`), and Windows (`windows-2025`). Race detection and lint run on Linux. A cgo-compatible C compiler is required for race detection.

The bootstrap tests build and run the CLI without Platform-Tools, an Android device, or an emulator. Android behavior and release binaries are outside these checks.

From the repository root, run:

```sh
gofmt -w cmd internal tests
go test ./...
go test -race ./...
go vet ./...
go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.14.0 run
go build ./cmd/droidctl
```

The CLI integration suite can also be run independently with `go test ./tests/integration`. It uses the Go toolchain on PATH to build a temporary executable.
