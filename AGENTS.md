# AGENTS.md

Guidance for coding agents and contributors working on volcago.

## What this repository is

volcago is a code generator: it reads a Go struct and writes a Cloud Firestore repository for it (`*_gen.go`).

| Path | Role |
|---|---|
| `cmd/volcago` | CLI entry point (flags → `generator.GenerateOption`) |
| `generator` | Parses the struct with go-easyparser and builds the template parameters |
| `generator/templates` | Templates for the generated code (embedded with `go:embed`) |
| `generator/testfiles` | Input structs and their generated output, used by the tests |
| `examples` | Generated code published as examples |
| `pkg` | Small helpers used by the generator |

`examples` and `generator/testfiles` are separate Go modules. They hold the code that uses the Firestore SDK, so the root module, which users install, does not require it. Run `go` commands for them inside their directories.

## Commands

```sh
make build                 # build ./bin/volcago
make bootstrap             # install the pinned mockgen into ./bin
make bootstrap_golangci_lint
make test                  # unit tests of every module
make lint                  # installs the pinned golangci-lint, then runs it (config: .github/.golangci.yml)
make gen_samples           # regenerate examples and generator/testfiles, then their mocks (after make bootstrap)
```

`make gen_samples` needs `flock` (util-linux; on macOS, `brew install flock`) a tar that takes `--null` (GNU tar or bsdtar, not BusyBox), and on Linux `getfacl` or a GNU or uutils `ls`. It owns every file under `examples` and `generator/testfiles` that starts with a volcago or MockGen header and removes the ones that no directive generates. It writes each file as you, with the mode of the file it replaces, and keeps no other attributes (ACLs, extended attributes, security labels). If it is interrupted or fails while publishing, fix the cause and run it again; immutable or append-only files and directories (`chattr +i`, `+a`) are not supported. It stops before changing anything at what it does not handle, for you to fix by hand: a path under those directories that is not ASCII or has control characters or backslashes (a stale generated file included), a generated file that belongs to another user, a directory at the path of an output, a directory with an ACL where an output is written, a file or directory of an output under another spelling, a vendor directory, a named pipe or another special file, a mount point, a local `replace` directive, or a `TMPDIR` inside the checkout.

Tests that talk to Firestore need the emulator and the `emulator` build tag:

```sh
gcloud beta emulators firestore start --host-port=localhost:8000
FIRESTORE_EMULATOR_HOST=localhost:8000 TZ=Asia/Tokyo make test TEST_OPT='-tags="emulator"'
```

The emulator tests do not clean up their data. Restart the emulator before running them again.

## Rules

- Never edit `*_gen.go` or files under `mock/` by hand. Change the templates or the generator, then run `make gen_samples` and commit the regenerated files together with the change. CI fails when the committed output differs from a fresh `make gen_samples`.
- A package in `examples` or `generator/testfiles` must load without its generated files and mocks: `make gen_samples` regenerates from the handwritten files only.
- The `//go:generate volcago ...` directives in `examples` and `generator/testfiles` define what is generated. `TestGolden` (`generator/golden_test.go`) renders each of them and fails when a file is out of date or no directive produces it. To add a case, add a directive and run `make gen_samples`.
- Keep changes to the generated code intentional. A refactoring of the generator must leave `make gen_samples` without a diff. A change to the generated code needs a test under `generator/testfiles/auto/tests` or `generator/testfiles/not_auto/tests` that shows the new behavior.
- The CLI flags, the generated API and the `generator` and `pkg` packages are public. Breaking changes go to v2 only.
- Releases of a major version are published in ascending order: the release workflows refuse a version below one already tagged, even when it is built again; a release whose publication failed is published by rerunning the failed jobs of its run, or, once the run can no longer be rerun, by running the release workflow on its tag (`gh workflow run release.yml --ref vX.Y.Z`). Release one version of a major at a time: push the tag of the next version only after the release of the previous one is published. Before pushing a release tag, run the `api-compat-release` workflow on the commit to release with its version (`gh workflow run api-compat-release.yml --ref master -f version=vX.Y.Z`) and wait for it to pass: a pushed tag can be fetched as a Go module at once. The release workflow checks again before publishing the binaries. It publishes only when an active tag ruleset of the repository blocks updates and deletions of the release tag, so that the published archives stay with the commit they were built from, and the repository must keep immutable releases enabled, so that a published release cannot change. After a release is published, add the digests of its archives to `scripts/release_digests.txt`: the compatibility check runs a released CLI only when its archive matches them.
- Keep `go.mod` buildable with the two supported Go releases (stable and oldstable); CI tests both.
- Commit messages use a type prefix such as `fix:`, `feat:`, `update:`, `refactor:`, `chore:`, `ci:` or `docs:`. Discussion of design decisions belongs in the issue or the pull request, not in files in the repository.
