#!/usr/bin/env bash
# Collect coverage across packages within each module so tests also count
# statements they exercise in sibling packages.
set -euo pipefail
cd "$(dirname "$0")/.."

outdir=${1:-coverage-report}
mkdir -p -- "$outdir"
outdir=$(cd -- "$outdir" && pwd)
summary="$outdir/summary.md"
functions="$outdir/func.txt"
package_profile=$(mktemp)
trap 'rm -f "$package_profile"' EXIT

# Use the same module discovery as the Makefile, including the bench harness.
modules=$(find . -name go.mod -not -path '*/.*' -exec dirname {} \; | sed 's|^\./||' | sort)

# Give cover one package at a time so it computes a statement-weighted total
# for each row from the same blocks used for the module total.
report_packages() {
	local profile=$1 packages package
	packages=$(awk 'NR > 1 { sub(/\/[^/]*$/, "", $1); print $1 }' "$profile" | sort -u) || return 1
	while IFS= read -r package; do
		[ -n "$package" ] || continue
		awk -v package="$package" '
			NR == 1 { print; next }
			{ path = $1; sub(/\/[^/]*$/, "", path); if (path == package) print }
		' "$profile" > "$package_profile" || return 1
		go tool cover -func "$package_profile" | awk -v package="$package" '
			$1 == "total:" { printf "| `%s` | %s |\n", package, $NF }
		' || return 1
	done <<< "$packages"
}

cat > "$summary" <<'EOF'
# Go statement coverage

`-coverpkg=./...` counts statements exercised by tests in other packages
within the same module. Each table uses the module's combined coverage profile.
EOF
: > "$functions"

status=0
while IFS= read -r dir; do
	name=${dir//\//-}
	[ "$dir" != . ] || name=core
	profile="$outdir/$name.out"
	printf '\n## Module `%s`\n\n' "$dir" >> "$summary"
	printf '== %s ==\n' "$dir" >> "$functions"
	echo "== coverage $dir =="
	if ! (cd "$dir" && go test -count=1 -covermode=set -coverpkg=./... -coverprofile="$profile" ./...); then
		rm -f -- "$profile"
		printf 'Coverage unavailable because `go test` failed.\n' >> "$summary"
		status=1
		continue
	fi
	if [ ! -s "$profile" ]; then
		printf 'Coverage unavailable because the profile is missing or empty.\n' >> "$summary"
		status=1
		continue
	fi
	if ! report=$(cd "$dir" && go tool cover -func "$profile"); then
		printf 'Coverage unavailable because `go tool cover` failed.\n' >> "$summary"
		status=1
		continue
	fi
	has_statements=$(awk 'NR > 1 && $2 > 0 { print "yes"; exit }' "$profile")
	if [ -z "$has_statements" ]; then
		printf 'No coverable statements.\n' >> "$summary"
		printf 'No coverable statements.\n\n' >> "$functions"
		continue
	fi
	printf '%s\n\n' "$report" >> "$functions"
	total=$(awk '$1 == "total:" { print $NF }' <<< "$report")
	{
		printf '| Package | Statement coverage |\n| --- | ---: |\n'
		if rows=$(cd "$dir" && report_packages "$profile"); then
			[ -z "$rows" ] || printf '%s\n' "$rows"
		else
			printf '| Package coverage unavailable | |\n'
			status=1
		fi
		printf '| **Module total** | **%s** |\n' "$total"
	} >> "$summary"
done <<< "$modules"

printf '\nEach total measures its own module.\n' >> "$summary"
exit "$status"
