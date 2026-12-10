#!/usr/bin/env bash
# Build and install with chainkit's shared implementation. Keep the old form:
#
#   scripts/install.sh                      every plugin, to the default bin
#   scripts/install.sh ~/bin lint spag      report-lint and report-spag, to ~/bin
#
# A plugin named with or without its report- prefix is accepted.
set -euo pipefail
root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)
chainkit=${CHAINKIT_DIR:-"$root/../chainkit"}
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
