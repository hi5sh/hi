# Releasing hi

One way, every time:

1. Add the release's entry at the end of `docs/changelog.md`:
   `### v2.6.N — what changed`, with a `- [x]` line for each change.
2. Commit everything with a subject that starts with the version:
   `v2.6.N: what changed`.
3. Run `make release`.

`make release` (`scripts/release.sh`) stops at the first thing wrong:

- **The repository:** on main, nothing uncommitted, nothing on
  origin/main missing here. The version is the changelog's last entry,
  its tag doesn't exist yet, and HEAD's subject starts with it.
- **Every check CI's Test runs:** gofmt, `go vet`, staticcheck v0.8.2,
  deadcode v0.52.0 (no output allowed), and `go test -race ./...`.
- **Then:** it tags HEAD, pushes main and the tag, and waits for the
  Release workflow.

The Release workflow (`.github/workflows/release.yml`) only checks the
changelog entry, builds the binaries and publishes them. It doesn't
test again: `make release` ran the tests just before. Test, Helper and
Templates still run on GitHub after the push. A failure there means a
fix and a new release.

`make check` runs the checks alone, without releasing.

After a release, `hi update --version v2.6.N` on the machines that need
it.
