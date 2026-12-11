#!/bin/sh
# Everything CI runs, in order: the report (a sibling checkout when present,
# else the pinned release), formatting, vet, unit tests, then the conformance
# harness over every plugin and the chains.
# Usage: scripts/check.sh [-update]   (-update rewrites golden files)
set -eu
cd "$(dirname "$0")/.."

pin() { sed -n "s/^$1: *\([^ #]*\).*/\1/p" versions; }
report_pin=$(pin report)
bin="$PWD/.cache/bin"
mkdir -p "$bin"

# report for the protocol tests. A sibling checkout is the current protocol and
# must win over any cached or pinned binary; a standalone checkout installs
# the pinned release instead.
if [ -d ../report/cmd/report ]; then
	echo "== building report from ../report"
	go -C ../report build -o "$bin/report" ./cmd/report
elif ! "$bin/report" version 2>/dev/null | grep -q "^report $report_pin\b" &&
     ! "$bin/report" version --json 2>/dev/null | grep -q "\"version\":\"$report_pin\""; then
	echo "== installing report $report_pin"
	GOBIN="$bin" go install "github.com/astr4liteEx/report/cmd/report@$report_pin"
fi
export REPORT_BIN="$bin/report"

# The pinned backends, once report-plugins-setup exists to fetch them.
if [ -d plugins/report-plugins-setup ]; then
	echo "== fetching backends"
	go build -o "$bin/report-plugins-setup" ./plugins/report-plugins-setup
	XDG_DATA_HOME="$PWD/.cache/data" "$bin/report-plugins-setup" backends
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
