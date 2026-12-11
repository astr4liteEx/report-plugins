#!/usr/bin/env bash
# Build and install with chainkit's shared implementation. Keep the old form:
#
#   scripts/install.sh                      every plugin, to the default bin
#   scripts/install.sh ~/bin lint spag      report-lint and report-spag, to ~/bin
#
# A plugin named with or without its report- prefix is accepted. The module
# builds only beside its sibling checkouts (report, report/sdk, prosecheck and
# chainkit); this script runs chainkit's shared installer from that workspace.
set -euo pipefail
root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)
chainkit=${CHAINKIT_DIR:-"$root/../chainkit"}
[ -d "$chainkit/scripts" ] || {
	echo "install.sh: no chainkit at $chainkit; checkout report-plugins beside chainkit, report, report/sdk and prosecheck, or use the release archive" >&2
	exit 2
}
args=()
if (($#)) && [[ $1 == --bin-dir ]]; then
	[ $# -ge 2 ] || { echo "install.sh: --bin-dir needs a directory" >&2; exit 2; }
	args+=(--bin-dir "$2")
	shift 2
elif (($#)) && [[ $1 != -* ]]; then
	args+=(--bin-dir "$1")
	shift
fi
for plugin in "$@"; do
	[[ $plugin == report-* ]] || plugin=report-$plugin
	args+=("$plugin")
done
exec "$chainkit/scripts/install.sh" --root "$root" "${args[@]}"
