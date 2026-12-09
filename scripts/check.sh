#!/bin/sh
# Everything CI runs, in order: the pinned rpt, formatting, vet, unit tests,
# then the conformance harness over every plugin and the chains.
# Usage: scripts/check.sh [-update]   (-update rewrites golden files)
set -eu
cd "$(dirname "$0")/.."

pin() { sed -n "s/^$1: *\([^ #]*\).*/\1/p" versions; }
rpt_pin=$(pin rpt)
bin="$PWD/.cache/bin"
mkdir -p "$bin"

# rpt for the protocol tests. A sibling checkout is the current protocol and
# must win over any cached or pinned binary; a standalone checkout installs
# the pinned release instead.
if [ -d ../rpt/cmd/rpt ]; then
	echo "== building rpt from ../rpt"
	go -C ../rpt build -o "$bin/rpt" ./cmd/rpt
elif ! "$bin/rpt" version 2>/dev/null | grep -q "^rpt $rpt_pin\b" &&
     ! "$bin/rpt" version --json 2>/dev/null | grep -q "\"version\":\"$rpt_pin\""; then
	echo "== installing rpt $rpt_pin"
	GOBIN="$bin" go install "github.com/astr4liteEx/rpt/cmd/rpt@$rpt_pin"
fi
export RPT_BIN="$bin/rpt"

# The pinned backends, once rpt-plugins-setup exists to fetch them.
if [ -d plugins/rpt-plugins-setup ]; then
	echo "== fetching backends"
	go build -o "$bin/rpt-plugins-setup" ./plugins/rpt-plugins-setup
	XDG_DATA_HOME="$PWD/.cache/data" "$bin/rpt-plugins-setup" backends
	export XDG_DATA_HOME="$PWD/.cache/data"
fi

echo "== gofmt"
unformatted=$(gofmt -l .)
if [ -n "$unformatted" ]; then
	echo "not gofmt'd:"; echo "$unformatted"; exit 1
fi

echo "== go vet"
go vet ./...

echo "== go test"
go test ./...

echo "== conformance"
go run ./conformance "$@"

echo "== packaging"
scripts/test-packaging.sh
