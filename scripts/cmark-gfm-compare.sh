#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

pin=0.29.0.gfm.14
sha256=1c1acf50c5e9939e170b6e017ec06fcf94abeb383670b819d091a285b7ba11fe
url="https://github.com/github/cmark-gfm/archive/refs/tags/$pin.tar.gz"
build_dir="$PWD/.local/cmark-gfm/$pin"
outdir=cmark-gfm-report
mkdir -p "$outdir"
summary="$outdir/summary.md"
log="$outdir/comparison.txt"
printf '# cmark-gfm comparison\n\nPinned CLI version `%s`.\n' "$pin" > "$summary"
: > "$log"

fail() {
	printf '\n%s\n' "$1" | tee -a "$summary" "$log" >&2
	exit 1
}

if [[ -n ${CMARK_GFM:-} ]]; then
	# Go runs the tests from bench/, so pass an absolute path.
	binary=$CMARK_GFM
	[[ $binary = /* ]] || binary="$PWD/$binary"
else
	binary="$build_dir/cmark-gfm"
fi
printf '\nCLI path `%s`.\n' "$binary" >> "$summary"

if [[ -z ${CMARK_GFM:-} && ! -x $binary ]]; then
	command -v cmake >/dev/null || fail 'Install cmake and a C compiler, then rerun `make cmark-gfm-compare`.'
	mkdir -p "$build_dir"
	build=$(mktemp -d "$build_dir/build.XXXXXXXX")
	trap 'rm -rf -- "$build"' EXIT
	echo "Building cmark-gfm $pin from $url" | tee -a "$log"
	if ! curl -fsSL --retry 3 "$url" -o "$build/source.tar.gz" 2>&1 | tee -a "$log"; then
		fail 'Could not download the pinned GitHub source tarball. Check connectivity to GitHub and rerun.'
	fi
	if ! (cd "$build" && printf '%s  source.tar.gz\n' "$sha256" | sha256sum -c -) 2>&1 | tee -a "$log"; then
		fail 'Could not verify the source tarball SHA-256. Check that the GitHub download matches the pinned release.'
	fi
	if ! tar -xzf "$build/source.tar.gz" -C "$build" 2>&1 | tee -a "$log"; then
		fail 'Could not extract the source tarball. Check available disk space and rerun.'
	fi
	# CMake 4 requires a policy floor for the pinned project's CMakeLists.txt.
	if ! { CMAKE_POLICY_VERSION_MINIMUM=3.5 cmake -S "$build/cmark-gfm-$pin" -B "$build/out" \
		-DCMARK_TESTS=OFF -DCMARK_SHARED=OFF -DCMARK_STATIC=ON -DCMAKE_BUILD_TYPE=Release &&
		cmake --build "$build/out" --parallel --target cmark-gfm; } 2>&1 | tee -a "$log"; then
		fail 'Could not build cmark-gfm. Check the CMake diagnostics in `comparison.txt` and verify that a C compiler is installed.'
	fi
	mv -f "$build/out/src/cmark-gfm" "$binary" || fail 'Could not save the CLI. Check permissions in the local build directory.'
fi

if ! version=$("$binary" --version 2>&1); then
	printf '%s\n' "$version" >&2
	fail 'Could not run cmark-gfm. Check the `CMARK_GFM` path or remove the local binary and rebuild.'
fi
printf '%s\n' "$version" | tee -a "$log"
read -r name actual_version _ <<< "$version"
if [[ $name != cmark-gfm || $actual_version != "$pin" ]]; then
	fail "Expected cmark-gfm $pin. Set \`CMARK_GFM\` to the pinned CLI or remove the local binary and rebuild."
fi

status=0
CMARK_GFM="$binary" go test -tags cmarkgfm -count=1 -v -run '^TestCmarkGFM' ./bench 2>&1 | tee -a "$log" || status=$?
if counts=$(grep -oE 'TestCmarkGFM[^:]+: [0-9]+ examples compared.*' "$log"); then
	printf '\n```text\n%s\n```\n' "$counts" >> "$summary"
fi
if (( status != 0 )); then
	fail 'Comparison failed. See `comparison.txt` for test errors and any undocumented disagreements.'
fi
[[ -n $counts ]] || fail 'Comparison did not report any examples. Check the test selection and `comparison.txt`.'
