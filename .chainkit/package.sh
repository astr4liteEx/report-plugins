# shellcheck shell=bash
# Sourced by chainkit's shared release and install scripts.
# shellcheck disable=SC2034
package_name=rpt-plugins
# rpt-plugins versions keep their v prefix.
# shellcheck disable=SC2034
package_strip_v=0
# Every plugin, listed explicitly so a missing or extra command is a review
# decision. scripts/test-packaging.sh checks this list against plugins/.
# shellcheck disable=SC2034
package_builds=(
	rpt-check=./plugins/rpt-check
	rpt-lint=./plugins/rpt-lint
	rpt-plugins-setup=./plugins/rpt-plugins-setup
	rpt-redact=./plugins/rpt-redact
	rpt-render-md=./plugins/rpt-render-md
	rpt-screenshot=./plugins/rpt-screenshot
	rpt-secrets=./plugins/rpt-secrets
	rpt-spag=./plugins/rpt-spag
	rpt-style=./plugins/rpt-style
)
# shellcheck disable=SC2034
package_files=(
	chains/rpt-plugins.yaml=chains/rpt-plugins.yaml
	README.md=README.md
	LICENSE=LICENSE
)

package_validate() {
	local tag=$1 snapshot=$3 pinned
	if [ "$snapshot" = 1 ]; then return 0; fi
	# Every plugin's --describe reports the versions file's version.
	pinned=$(sed -n 's/^rpt-plugins: *\([^ #]*\).*/\1/p' versions)
	if [ "$pinned" != "$tag" ]; then
		echo "release.sh: versions says rpt-plugins: $pinned, but the tag is $tag" >&2
		return 1
	fi
	return 0
}

package_stage() {
	local stage=$1
	# Directories are not data; keep their modes independent of the caller's umask.
	find "$stage" -type d -exec chmod 755 {} +
}
