#!/bin/bash -eu

cd "$SRC/mdflow"
export GOWORK="$PWD/go.work"

# These dependencies belong only to the container's copy of the workspace.
go install github.com/AdamKorcz/go-118-fuzz-build@latest

build_module() (
  cd "$1"
  shift
  scratch=$(mktemp -d)
  hidden_tests="$scratch/external-tests"
  mkdir "$hidden_tests"
  restore_tests() {
    shopt -s nullglob
    local file
    for file in "$hidden_tests"/*; do
      mv "$file" .
    done
    rm -f "$scratch/fuzz.mod" "$scratch/fuzz.sum"
    rmdir "$hidden_tests" "$scratch"
  }
  trap restore_tests EXIT

  # go get resolves the current module's graph outside workspace mode. Use
  # a scratch modfile so it can fetch the shim without unpublished releases.
  shim=github.com/AdamKorcz/go-118-fuzz-build
  printf 'module cfl-deps\n\ngo 1.26.0\n' > "$scratch/fuzz.mod"
  GOWORK=off go get -modfile="$scratch/fuzz.mod" "$shim/testing"
  version=$(go mod edit -json "$scratch/fuzz.mod" |
    jq -er --arg shim "$shim" '.Require[] | select(.Path == $shim) | .Version')
  go mod edit -require="$shim@$version"

  # The native builder promotes _test.go files to build sources. Keep the
  # in-package tests available and temporarily move tests in the _test package.
  external_tests=$(go list -tags gofuzz -f '{{range .XTestGoFiles}}{{println .}}{{end}}' .)
  while IFS= read -r file; do
    if [[ -n "$file" ]]; then
      mv "$file" "$hidden_tests/"
    fi
  done <<< "$external_tests"

  while (( $# > 0 )); do
    compile_native_go_fuzzer . "$1" "$2"
    # Some versions of the helper return success if they cannot find a target.
    test -x "$OUT/$2"
    shift 2
  done
)

build_module . \
  FuzzHTML fuzz_html \
  FuzzStreamMatchesBatch fuzz_stream_matches_batch \
  FuzzText fuzz_text
build_module all FuzzAllProfiles fuzz_all_profiles

# ClusterFuzzLite forwards CFL_EXTRA_* variables to the builder container.
# PR, batch, and prune leave CFL_EXTRA_SKIP_GOLDMARK unset so both Goldmark
# differentials are built. Set it to 1 only for a manual run that must omit
# fuzz_goldmark_commonmark and fuzz_goldmark_gfm.
if [[ ${CFL_EXTRA_SKIP_GOLDMARK:-0} != 1 ]]; then
  # Keep the fixture tree under $OUT so it follows the binaries when the
  # build check or runner relocates them.
  fixtures="$OUT/fixtures"
  mkdir -p "$fixtures/testdata" "$fixtures/bench/testdata" "$fixtures/extension/gfm/testdata"
  cp testdata/spec.json "$fixtures/testdata/"
  cp bench/testdata/goldmark-*.json "$fixtures/bench/testdata/"
  cp extension/gfm/testdata/spec.txt "$fixtures/extension/gfm/testdata/"

  build_module bench \
    FuzzGoldmarkCommonMark fuzz_goldmark_commonmark \
    FuzzGoldmarkGFM fuzz_goldmark_gfm
fi
