#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

base=${1:-${BASE:-${GITHUB_BASE_SHA:-}}}
if [[ -z "$base" ]]; then
	base=$(git rev-parse --verify --quiet 'refs/remotes/origin/master^{commit}') || {
		echo "Usage: $0 <baseline revision> (or set BASE or GITHUB_BASE_SHA)" >&2
		exit 1
	}
fi

outdir=${OUTDIR:-benchstat-report}
mkdir -p -- "$outdir"
outdir=$(cd -- "$outdir" && pwd)
rm -f -- "$outdir/"{old.txt,new.txt,benchstat.txt,summary.md}

benchstat_version=v0.0.0-20261117185222-4febdb082b2c
# Go matches slash-separated name components. gomark appears at both depths.
skip=${BENCHSTAT_SKIP-/gomark|//gomark}
flags=(-run '^$' -bench . -benchmem -count "${COUNT:-5}" -timeout 20m)
if [[ -n "$skip" ]]; then
	flags+=(-skip "$skip")
fi
if [[ -n ${BENCHTIME:-} ]]; then
	flags+=(-benchtime "$BENCHTIME")
fi

head_sha=$(git rev-parse HEAD)
head_subject=$(git show -s --format=%s "$head_sha")
go_version=$(go version)

if [[ ${GITHUB_EVENT_NAME:-} == push && "$base" =~ ^0+$ ]]; then
	base_sha=$base
	base_subject='no previous tip for this new branch'
else
	if ! base_sha=$(git rev-parse --verify --quiet --end-of-options "$base^{commit}"); then
		git fetch --no-tags --no-write-fetch-head -- origin "$base"
		base_sha=$(git rev-parse --verify --end-of-options "$base^{commit}")
	fi
	base_subject=$(git show -s --format=%s "$base_sha")

	scratch=$(mktemp -d)
	scratch=$(cd -- "$scratch" && pwd)
	cleanup() {
		if [[ -d "$scratch/base" ]]; then
			git worktree remove --force "$scratch/base" || true
		fi
		rm -rf -- "$scratch" || true
	}
	trap cleanup EXIT
	trap 'exit 130' INT
	trap 'exit 143' TERM

	git worktree add --detach "$scratch/base" "$base_sha"
	GOWORK=off GOBIN="$scratch/bin" go install "golang.org/x/perf/cmd/benchstat@$benchstat_version"

	run_benchmarks() {
		local tree=$1 output=$2
		(cd -- "$tree" && GOWORK="$PWD/go.work" go test "${flags[@]}" ./bench) | tee "$output"
		if ! grep -Eq '^Benchmark[^[:space:]]+[[:space:]]+[0-9]+[[:space:]]' "$output"; then
			echo "No benchmark results in $output" >&2
			exit 1
		fi
	}

	echo "== baseline benchmarks ($base_sha) =="
	run_benchmarks "$scratch/base" "$outdir/old.txt"
	echo "== head benchmarks ($head_sha) =="
	run_benchmarks "$PWD" "$outdir/new.txt"
	(cd -- "$outdir" && "$scratch/bin/benchstat" old.txt new.txt > benchstat.txt)
	if [[ ! -s "$outdir/benchstat.txt" ]]; then
		echo "benchstat produced no output" >&2
		exit 1
	fi
fi

{
	printf '# Go benchmark comparison\n\n'
	printf -- '- Baseline `%s` (%s)\n- Head `%s` (%s)\n' "$base_sha" "$base_subject" "$head_sha" "$head_subject"
	printf -- '- Go `%s`\n- benchstat `%s`\n' "$go_version" "$benchstat_version"
	printf -- '- Command `go test'
	printf ' %q' "${flags[@]}"
	printf ' ./bench`\n'
	if [[ -z "$skip" ]]; then
		printf -- '- Skip disabled (`BENCHSTAT_SKIP` is empty)\n'
	fi
	if [[ -f "$outdir/benchstat.txt" ]]; then
		printf '\nBoth sides ran on the same machine in the same job. GitHub-hosted runners are noisy. '
		printf 'Treat this as a directional report only. It does not serve as a statistically significant regression test or a merge gate. '
		printf 'Any p-values and `~` deltas below are benchstat output.\n\n'
		printf '```\n'
		cat "$outdir/benchstat.txt"
		printf '```\n'
	else
		printf '\nNo comparison is possible because this push created a branch with no previous tip.\n'
	fi
} > "$outdir/summary.md"
