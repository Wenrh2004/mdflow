#!/usr/bin/env bash
# release pins every published module's internal requirements to VERSION,
# commits that change, and tags the root module and every nested module at the
# resulting commit. Tags are created locally.
#
# Publishing is two steps. GitHub does not emit a tag push event when more than
# three tags are pushed together, so .github/workflows/release.yml (on the root
# tag) would not start if the root tag shared a push with the nested module
# tags. Step 1 pushes only the nested module tags, then git ls-remote --tags
# origin must show each of them pointing at this commit. Step 2 pushes the root
# tag by itself. The branch, when it needs a push, is its own push and is never
# bundled with the root tag. --no-follow-tags keeps push.followTags from adding
# the root tag to an earlier push.
#
#   scripts/release.sh v0.2.0          # prepare the commit and tags, print the pushes
#   scripts/release.sh v0.2.0 --push   # ...and perform those pushes, nested tags first
set -euo pipefail
cd "$(dirname "$0")/.."
source scripts/modules.sh

version="${1:-}"
push="${2:-}"
if ! [[ "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]]; then
	echo "usage: scripts/release.sh vMAJOR.MINOR.PATCH [--push]" >&2
	exit 2
fi
if [ -n "$push" ] && [ "$push" != "--push" ]; then
	echo "usage: scripts/release.sh vMAJOR.MINOR.PATCH [--push]" >&2
	exit 2
fi
if [ -n "$(git status --porcelain)" ]; then
	echo "working tree is not clean" >&2
	exit 1
fi

modules=$(published_modules)
for dir in $modules; do
	while read -r path _; do
		[ -n "$path" ] && go mod edit -require="$path@$version" "$dir/go.mod"
	done < <(internal_requires "$dir/go.mod")
done
# bench is not published, but its requirements should name the release too.
while read -r path _; do
	[ -n "$path" ] && go mod edit -require="$path@$version" bench/go.mod
done < <(internal_requires bench/go.mod)

scripts/check-modules.sh
make test

if [ -n "$(git status --porcelain)" ]; then
	git commit -am "release: $version"
fi

expected=$(git rev-parse HEAD)
nested=()
for dir in $modules; do
	nested+=("$dir/$version")
done
if [ "${#nested[@]}" -eq 0 ]; then
	echo "no published nested modules found" >&2
	exit 1
fi

git tag -a "$version" -m "mdflow $version"
for tag in "${nested[@]}"; do
	git tag -a "$tag" -m "mdflow $tag"
done

branch=$(git rev-parse --abbrev-ref HEAD)
needs_branch_push=0
if [ "$branch" != "HEAD" ]; then
	remote_ref="refs/remotes/origin/$branch"
	if ! git rev-parse --verify --quiet "$remote_ref" >/dev/null; then
		needs_branch_push=1
	elif ! git merge-base --is-ancestor "$expected" "$remote_ref"; then
		needs_branch_push=1
	fi
fi

# confirm_nested_tags exits non-zero unless every tag is on origin and points
# at expected. Annotated tags are checked via the peeled commit (refs/tags/name^{}).
confirm_nested_tags() {
	local expected="$1"
	shift
	local count=$#
	local listing="" bad=0 name sha peeled sha_line ref
	listing=$(git ls-remote --tags origin)
	for name in "$@"; do
		sha=""
		peeled=""
		while IFS=$'\t' read -r sha_line ref || [ -n "${sha_line:-}" ]; do
			[ -n "$sha_line" ] || continue
			if [ "$ref" = "refs/tags/${name}^{}" ]; then
				peeled=$sha_line
			elif [ "$ref" = "refs/tags/${name}" ]; then
				sha=$sha_line
			fi
		done <<< "$listing"
		if [ -n "$peeled" ]; then
			if [ "$peeled" != "$expected" ]; then
				echo "nested tag $name points at $peeled, want $expected" >&2
				bad=1
			fi
		elif [ -z "$sha" ]; then
			echo "nested tag $name is missing on origin" >&2
			bad=1
		elif [ "$sha" != "$expected" ]; then
			echo "nested tag $name points at $sha, want $expected" >&2
			bad=1
		fi
	done
	if [ "$bad" -ne 0 ]; then
		echo "not pushing $version: nested module tags are missing or do not point at $expected" >&2
		exit 1
	fi
	echo "confirmed $count nested module tags on origin at $expected"
}

if [ "$push" = "--push" ]; then
	echo "pushing ${#nested[@]} nested module tags"
	git push --no-follow-tags origin "${nested[@]}"
	echo "checking nested module tags on origin"
	confirm_nested_tags "$expected" "${nested[@]}"
	if [ "$needs_branch_push" -eq 1 ]; then
		echo "pushing $branch without tags"
		git push --no-follow-tags origin "$branch"
	fi
	echo "pushing root tag $version"
	git push --no-follow-tags origin "$version"
else
	short=${expected:0:7}
	echo "tagged $((1 + ${#nested[@]})) modules at $short; publish in this order:"
	echo "  git push --no-follow-tags origin ${nested[*]}"
	echo "Verify every nested module tag is on origin and points at $expected before pushing the root tag:"
	echo "  git ls-remote --tags origin"
	if [ "$needs_branch_push" -eq 1 ]; then
		echo "Push $branch on its own. Do not bundle it with the root tag:"
		echo "  git push --no-follow-tags origin $branch"
	fi
	echo "Only after that check succeeds, push the root tag by itself:"
	echo "  git push --no-follow-tags origin $version"
fi
