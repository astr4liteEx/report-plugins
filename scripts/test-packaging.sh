#!/usr/bin/env bash
# Exercise both Linux archives and both installation paths without publishing.
set -euo pipefail
root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)
cd "$root"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

plugins=$(find plugins -mindepth 1 -maxdepth 1 -type d -name 'report-*' -printf '%f\n' | sort)
(
	# shellcheck source=/dev/null
	source .chainkit/package.sh
	# The explicit build list must name every plugin directory and no other.
	listed=()
	# shellcheck disable=SC2154 # assigned by the sourced package definition
	for item in "${package_builds[@]}"; do listed+=("${item%%=*}"); done
	if [ "$(printf '%s\n' "${listed[@]}" | sort)" != "$(printf '%s\n' "$plugins" | sort)" ]; then
		echo "package_builds does not match plugins/" >&2
		exit 1
	fi
	pinned=$(sed -n 's/^report-plugins: *\([^ #]*\).*/\1/p' versions)
	package_validate "$pinned" "${pinned#v}" 0
	if package_validate v999999999.0.0 999999999.0.0 0 2>/dev/null; then
		echo "mismatched release pin was accepted" >&2
		exit 1
	fi
	package_validate v999999999.0.0 999999999.0.0 1
)

scripts/release.sh --snapshot --output "$tmp/one"
# Archive bytes must not depend on the caller's umask.
(umask 077; scripts/release.sh --snapshot --output "$tmp/two")
for name in SHA256SUMS report-plugins_snapshot_linux_amd64.tar.gz report-plugins_snapshot_linux_arm64.tar.gz; do
	cmp "$tmp/one/$name" "$tmp/two/$name"
done
if find "$tmp/one" -maxdepth 1 -type f -printf '%f\n' | grep -Eq 'darwin|windows|zip$'; then
	echo "non-Linux archive was built" >&2
	exit 1
fi
(cd "$tmp/one" && sha256sum -c SHA256SUMS)
for arch in amd64 arm64; do
	name="report-plugins_snapshot_linux_$arch"
	tar -tzf "$tmp/one/$name.tar.gz" >"$tmp/contents"
	for entry in install.sh .chainkit/package.sh README.md LICENSE chains/report-plugins.yaml $plugins; do
		grep -Fx "$name/$entry" "$tmp/contents" >/dev/null
	done
done

arch=$(go env GOARCH)
case $arch in amd64 | arm64) ;; *) echo "unsupported test architecture: $arch" >&2; exit 1 ;; esac
mkdir -p "$tmp/unpacked"
tar -xzf "$tmp/one/report-plugins_snapshot_linux_$arch.tar.gz" -C "$tmp/unpacked"
archive="$tmp/unpacked/report-plugins_snapshot_linux_$arch"
bash "$archive/install.sh" --bin-dir "$tmp/archive-bin"
for plugin in $plugins; do
	[ -x "$tmp/archive-bin/$plugin" ] || { echo "archive is missing $plugin" >&2; exit 1; }
done
case $("$tmp/archive-bin/report-lint" --describe) in
*'"version":"snapshot"'*) ;;
*) echo "archive report-lint --describe does not report snapshot" >&2; exit 1 ;;
esac

# Keep the old positional bin directory and short plugin names working.
scripts/install.sh "$tmp/source-bin" lint spag
for plugin in report-lint report-spag; do
	[ -x "$tmp/source-bin/$plugin" ] || { echo "source install is missing $plugin" >&2; exit 1; }
done
if [ -e "$tmp/source-bin/report-check" ]; then
	echo "source install ignored the plugin selection" >&2
	exit 1
fi
source_version=$("$tmp/source-bin/report-lint" --describe | sed -n 's/.*"version":"\([^"]*\)".*/\1/p')
[ -n "$source_version" ] || { echo "source report-lint has no version" >&2; exit 1; }
case $("$tmp/source-bin/report-spag" --describe) in
*'"version":"'"$source_version"'"'*) ;;
*) echo "source plugins report different versions" >&2; exit 1 ;;
esac
