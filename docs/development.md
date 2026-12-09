# Development and CI

Use this guide to set up local tools, find commands, and maintain CI and dependencies. See the [contribution guide](../CONTRIBUTING.md) for preparing and submitting changes.

## Setup

- Use Linux or macOS on x64 or arm64.
- Install Git and Make.
- Install a C compiler if you plan to run the Go race detector, including through `make check`.
- Download mise from the [release page](https://github.com/jdx/mise/releases) and check its published digest. Use the version in the [CI setup action](../.github/actions/setup-mise/action.yml) to match continuous integration (CI).
- Install the GitHub command-line tool if you need to regenerate or verify the Actions lockfile.

The [mise config](../.config/mise/config.toml) sets `min_version` for mise and pins the tool versions. The [mise lockfile](../.config/mise/mise.lock) records the download URLs and checksums for each supported platform.

Review the mise config. Then run this command from the repository root before choosing a setup below.

```sh
mise trust .config/mise/config.toml
```

### Set up documentation tools

Complete the [common setup steps](#setup). From the repository root, run:

```sh
make install-docs-apply
```

This installs Node.js and pnpm, then runs `pnpm install --frozen-lockfile` to install the textlint dependencies from `pnpm-lock.yaml`.

### Set up Go tools

Complete the [common setup steps](#setup). From the repository root, run `make install-go-apply` to install Go and golangci-lint and download Go modules.

[go.mod](../go.mod) declares the required Go version. The mise config pins Go and golangci-lint. `GOTOOLCHAIN=local` keeps Go from switching toolchains during mise tasks.

### Set up both toolchains

Complete the [common setup steps](#setup). Then run these commands from the repository root:

```sh
make install
make install-apply
make versions
```

`make install` previews tool installation and lists the dependency commands. `make install-apply` installs both sets of pinned tools and their dependencies. `make versions`, `make lint`, and `make check` use both toolchains.

## Commands

Run `make help` from the repository root for the full list of targets. Use `make tasks` to see the underlying mise tasks. The [Makefile](../Makefile) and [mise config](../.config/mise/config.toml) define the commands.

- `make check` runs lint, tests, race detection, and build. It uses both toolchains.
- `make docs-lint` runs textlint with the documentation toolchain. See the [writing guide](writing.md#check-documentation-with-textlint) for rule details.
- `make go-audit` checks for reachable known Go vulnerabilities with the Go toolchain.

golangci-lint runs errcheck, govet, staticcheck's SA checks, and unused. CI also runs `go vet ./...` directly to run the standard Go analyzers required by the release checklist. The vulnerability scan runs separately because it consults the Go vulnerability database. Exit status 3 from govulncheck indicates a finding. Installation failures and other scan errors fail the job with their own output.

## GitHub Actions

[lint.yml](../.github/workflows/lint.yml) contains the lint, Go audit, and Actions lockfile jobs. [test.yml](../.github/workflows/test.yml) contains the platform test job. Both workflows run on pushes to `main`, pull requests, and manual dispatches.

The lint workflow checks style, scans Go dependencies, and verifies the Actions lockfile on Ubuntu. The test workflow runs Go tests with and without the race detector and builds on Ubuntu by default.

To run the same checks on macOS alongside Ubuntu, open the **Test** workflow in GitHub Actions, select **Run workflow**, and enable `include_macos`. This temporary setup avoids requesting macOS runners in routine CI while [GitHub Community discussion #211885](https://github.com/orgs/community/discussions/211885) tracks runner allocation failures.

The setup action verifies the downloaded mise archive against a digest stored in the action. Jobs use read-only repository permissions and disable checkout credential persistence. The lockfile check uses the job's built-in GitHub token. The Go jobs require no Android SDK, ADB, device, emulator, or repository secrets.

The toolchain was verified locally on Linux x64. Record successful GitHub runner results before claiming verification on hosted runners or other architectures. Windows setup is currently outside the supported development environment.

## Dependency updates

Renovate inherits the [shared base, Actions lock, Go, and Node.js presets](https://github.com/gkzz/renovate-config). Go module updates request `go mod tidy` and include indirect dependencies. Renovate skips major updates to indirect dependencies and standalone changes to the `go` directive. Review changes to the required Go version that come with dependency updates.

- For textlint dependency updates, refresh `pnpm-lock.yaml` and run `make install-docs-apply` and `make docs-lint`.
- Renovate separates Node.js patch and minor updates from each other and from the toolchain group. It skips Node.js major updates.
- When Node.js or pnpm pins change, run `mise lock` and verify that `make install-docs-apply` succeeds with the frozen pnpm lockfile. For a pnpm major update, review any changes to the lockfile format and resolved dependencies before committing it.
- For Go or golangci-lint updates, confirm that the linter supports the selected Go release series. Run `mise lock`, `make install-apply`, `make versions`, and `make check`. If the Go version in `go.mod` changes, test with that version as well. Check the new Go patch with `make go-audit`.
- Renovate groups the required mise version, the CI version, and the four release archive digests in a single update. Review the digests against the upstream release and check installation on Linux and macOS.
- Renovate can update the mise lockfile if its server allows mise execution. If lockfile regeneration was skipped, regenerate with `mise lock` and include the result with the pins.
- Renovate's GitHub Actions manager regenerates `actions.lock` for tracked workflow updates on supported deployments. Confirm the updated refs and resolved commits in the first dependency PR. When the extension version changes, check that the workflow pin matches `constraints.ghActionsLock` in the shared Actions lock preset.

For manual workflow updates, install GitHub CLI and authenticate to GitHub. Install the extension with the command in the [lockfile verification job](../.github/workflows/lint.yml). Then run these commands from the repository root:

```sh
gh actions-lock
gh actions-lock --verify
```

Review and commit the generated `.github/workflows/actions.lock` together with the workflow changes. External actions use full release tags, with the resolved commits recorded in the lockfile. The workspace-local mise action only has shell steps. The extension reports that it cannot follow this local path while verifying the external action pins. GitHub documents runner enforcement for Enterprise Cloud. The verification job checks the refs through the GitHub API. See the [shared Actions lock guide](https://github.com/gkzz/renovate-config/blob/main/docs/actions-lock.md) and [GitHub's lockfile documentation](https://docs.github.com/en/actions/how-tos/secure-your-work/lock-workflow-dependencies).

The Go check layout follows [renodash PR #134](https://github.com/gkzz/renodash/pull/134) at merge commit `fc122f3b529cbd50aa304d745c25e09050f25168`. droidctl adds race detection and a direct vet check to cover the v0.1.0 release checklist.
