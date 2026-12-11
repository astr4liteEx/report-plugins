#!/bin/sh
# Everything CI runs, in order: the sibling report checkout, formatting, vet,
# unit tests, the shared chainkit conformance check, then this repo's
# conformance harness over every plugin and the chains.
# Usage: scripts/check.sh [-update]   (-update rewrites golden files)
set -eu
cd "$(dirname "$0")/.."

bin="$PWD/.cache/bin"
mkdir -p "$bin"

# report for the protocol tests. This project is checkout-only: the sibling
# report checkout is the supported build, never a published `go install`.
[ -d ../report/cmd/report ] || {
	echo "check.sh: checkout report beside report-plugins (no go install path)" >&2
	exit 2
}
echo "== building report from ../report"
go -C ../report build -o "$bin/report" ./cmd/report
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

echo "== shared conformance"
runner=${CHAINKIT_CONFORMANCE:-../chainkit/conformance/conformance.py}
[ -f "$runner" ] || { echo "chainkit conformance runner not found; set CHAINKIT_CONFORMANCE" >&2; exit 2; }
shared=$(mktemp -d)
trap 'rm -rf "$shared"' EXIT
go build -o "$shared/report-lint" ./plugins/report-lint
python3 "$runner" "$shared/report-lint" --spec "${runner%/*}/specs/report-plugins-lint.json" --allow-blocked

echo "== conformance"
go run ./conformance "$@"

echo "== packaging"
scripts/test-packaging.sh
