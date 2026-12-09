#!/usr/bin/env bash
# The one way to release hi: make release (docs/releasing.md).
#
# The version is the changelog's last entry. The release commit is HEAD,
# made already, its subject starting "<version>: ". This checks that, runs
# every check CI's Test runs, then tags, pushes main and the tag, and waits
# for the Release workflow, which only builds and publishes.
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"

fail() { echo "make release: $*" >&2; exit 1; }
step() { printf '\n== %s\n' "$*"; }

version=$(grep -E '^### v[0-9]' docs/changelog.md | tail -1 | awk '{print $2}')
[[ -n "$version" ]] || fail "docs/changelog.md has no '### v…' entry"

step "Release $version: the state of the repository"
[[ "$(git branch --show-current)" == main ]] || fail "not on main"
[[ -z "$(git status --porcelain)" ]] || fail "uncommitted changes: commit or stash them first"
git fetch -q origin main
[[ -z "$(git rev-list HEAD..origin/main)" ]] || fail "origin/main has commits this checkout hasn't: pull first"
git rev-parse -q --verify "refs/tags/$version" >/dev/null && fail "tag $version exists already: add the next version's changelog entry"
git ls-remote --exit-code --tags origin "refs/tags/$version" >/dev/null 2>&1 && fail "tag $version exists on origin already"
subject=$(git log -1 --format=%s)
[[ "$subject" == "$version: "* ]] || fail "HEAD's subject is \"$subject\"; the release commit's starts with \"$version: \""
echo "ok: main, clean, $version is the changelog's last entry and HEAD's subject"

step "Format"
unformatted=$(gofmt -l cmd internal embed.go)
[[ -z "$unformatted" ]] || fail "gofmt -w these files: $unformatted"

step "Vet"
go vet ./...

step "Staticcheck"
go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...

step "No code that nothing calls"
# deadcode exits 0 when it finds some: its output is the test.
unused=$(go run golang.org/x/tools/cmd/deadcode@v0.52.0 ./...)
[[ -z "$unused" ]] || fail "nothing calls these; remove them, or move a test's helper into a _test.go file:
$unused"

step "Tests, with the race detector"
go test -race ./...

step "Tag and push"
git tag "$version"
git push -q origin main
git push -q origin "$version"
echo "pushed main and $version"

step "The Release workflow"
run=""
for _ in $(seq 1 30); do
  run=$(gh run list --workflow Release --event push --limit 5 --json databaseId,headBranch \
    -q ".[] | select(.headBranch == \"$version\") | .databaseId" | head -1)
  [[ -n "$run" ]] && break
  sleep 2
done
[[ -n "$run" ]] || fail "no Release run for $version showed up; look at https://github.com/hi5sh/hi/actions"
if ! gh run watch "$run" --exit-status --interval 10 >/dev/null; then
  fail "the Release run failed: gh run view $run --log-failed"
fi
echo "Released $version: https://github.com/hi5sh/hi/releases/tag/$version"
echo "Test, Helper and Templates go on on GitHub: gh run list --limit 5"
echo "Next: hi update --version $version on the machines that need it."
