# docs/releasing.md says how a release goes.

.PHONY: check release

# Every check CI's Test workflow runs.
check:
	@unformatted=$$(gofmt -l cmd internal embed.go); \
	if [ -n "$$unformatted" ]; then echo "gofmt -w these files:"; echo "$$unformatted"; exit 1; fi
	go vet ./...
	go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...
	@unused=$$(go run golang.org/x/tools/cmd/deadcode@v0.52.0 ./...); \
	if [ -n "$$unused" ]; then echo "Nothing calls these:"; echo "$$unused"; exit 1; fi
	go test -race ./...

# The checks, then the tag, the push, and the Release workflow.
release:
	@scripts/release.sh
