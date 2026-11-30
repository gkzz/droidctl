# Development and CI

## Setup

Use Linux or macOS on x64 or arm64 with Git, Make, mise, and a C compiler for the race detector. Install mise 2026.11.8 for parity with CI. Use the [mise releases](https://github.com/jdx/mise/releases/tag/v2026.11.8) to download it and verify the published digest. GitHub CLI is needed to regenerate or verify the Actions lockfile.

`go.mod` declares Go 1.27.0 as the minimum supported version. Daily development and CI use Go 1.27.4 and golangci-lint 2.14.0 from `.config/mise/config.toml`. The generated mise lockfile records the download URLs and checksums for each configured platform. `GOTOOLCHAIN=local` keeps Go from silently switching toolchains during mise tasks.

Run these commands from the repository root after reviewing the mise config:

```sh
mise trust .config/mise/config.toml
make install
make install-apply
make versions
make check
```

`make install` previews the locked tool installation and lists the Go module download. `make install-apply` runs the locked install and downloads the Go modules.

## Commands

| Command | Purpose |
| --- | --- |
| `make help` | List Make targets. |
| `make install` | Preview installation. |
| `make install-apply` | Install locked tools and download Go modules. |
| `make tasks` | List mise tasks. |
| `make versions` | Show mise, Go, and golangci-lint versions. |
| `make go-fmt` | Format Go files with gofmt. |
| `make go-lint` | List unformatted files and run golangci-lint. |
| `make go-vet` | Run the standard Go vet checks. |
| `make go-test` | Run Go tests. |
| `make go-test-race` | Run Go tests with cgo and the race detector. |
| `make go-build` | Check that all Go packages build. |
| `make go-audit` | Build govulncheck v1.10.0 in a temporary directory and scan reachable known vulnerabilities. |
| `make lint` | Run formatting checks, golangci-lint, and Go vet. |
| `make test` | Run Go tests. |
| `make check` | Run lint, tests, race detection, and build. |

golangci-lint runs errcheck, govet, staticcheck's SA checks, and unused. CI also runs `go vet ./...` directly to satisfy the release checklist using the Go toolchain's standard analyzer selection. The vulnerability scan runs separately because it consults the Go vulnerability database. Exit status 3 from govulncheck indicates a finding. Installation failures and other scan errors fail the job with their own output.

## GitHub Actions

`lint.yml` contains the lint, Go audit, and Actions lockfile jobs. `test.yml` contains the platform test job. Both workflows run on pushes to `main`, pull requests, and manual dispatches.

| Job | Runner | Checks |
| --- | --- | --- |
| Lint | Ubuntu | `make lint` |
| Go audit | Ubuntu | `make go-audit` |
| Test | Ubuntu and macOS | `make test`, `make go-test-race`, `make go-build` |
| Verify Actions lockfile | Ubuntu | `gh actions-lock --verify` |

The Go jobs use the same mise config, lockfile, and Make targets as local development. The setup action verifies the downloaded mise archive against a digest stored in the action. Jobs use read-only repository permissions and disable checkout credential persistence. The lockfile check uses the job's built-in GitHub token. The Go jobs require no Android SDK, ADB, device, emulator, or repository secrets.

The toolchain was verified locally on Linux x64. macOS is configured in CI. Record successful GitHub runner results before claiming verification on hosted runners or other architectures. Windows setup is currently outside the supported development environment.

## Dependency updates

Renovate inherits the [shared base, Actions lock, and Go presets](https://github.com/gkzz/renovate-config). Go module updates request `go mod tidy` and include indirect dependencies while suppressing indirect major updates and standalone updates to the minimum Go directive. Review any changes to the Go minimum pulled in by dependency updates.

- For Go or golangci-lint updates, confirm that the linter supports the selected Go release series. Run `mise lock`, `make install-apply`, `make versions`, and `make check`. Test the declared Go minimum separately if it changes. Check the new Go patch with `make go-audit`.
- Renovate groups the mise minimum, the CI version, and the four release archive digests in a single update. Review the digests against the upstream release and check installation on Linux and macOS.
- Renovate can update the mise lockfile if its server allows mise execution. If lockfile regeneration was skipped, regenerate with `mise lock` and include the result with the pins.
- Renovate's GitHub Actions manager regenerates `actions.lock` for tracked workflow updates on supported deployments. Confirm the updated refs and resolved commits in the first dependency PR. Review the extension version in both the workflow and the Renovate constraint when it changes.

For manual workflow updates, install GitHub CLI, authenticate to GitHub, and run:

```sh
gh extension install github/gh-actions-lock --pin v0.4.1
gh actions-lock
gh actions-lock --verify
```

Review and commit the generated `.github/workflows/actions.lock` together with the workflow changes. External actions use full release tags, with the resolved commits recorded in the lockfile. The workspace-local mise action only has shell steps. The extension reports that it cannot follow this local path while verifying the external action pins. GitHub documents runner enforcement for Enterprise Cloud. The verification job checks the refs through the GitHub API. See the [shared Actions lock guide](https://github.com/gkzz/renovate-config/blob/main/docs/actions-lock.md) and [GitHub's lockfile documentation](https://docs.github.com/en/actions/how-tos/secure-your-work/lock-workflow-dependencies).

The Go check layout follows [renodash PR #134](https://github.com/gkzz/renodash/pull/134) at merge commit `fc122f3b529cbd50aa304d745c25e09050f25168`. droidctl adds race detection and a direct vet check to cover the v0.1.0 release checklist.
