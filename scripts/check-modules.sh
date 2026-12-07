#!/usr/bin/env bash
# check-modules verifies that every published module can be consumed outside
# this repository: no replace directives (the go command ignores them in a
# dependency, so a published replace is a module no one else can build), and
# every internal requirement pinned to one shared version.
#
# bench is not published and keeps local replace directives. An isolated
# bench build (GOWORK=off) fetches every mdflow module those replaces omit.
# Unpublished extensions are not on the proxy, so the build fails. The
# replace closure below is the check that stops that gap: it failed the
# recorded graph from 4b30aae^ (autolink), and the same omission was fixed
# again for alert (210c143) and footnote (af1c54c).
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
source scripts/modules.sh

check_bench_replaces() {
	python3 - "$1" "$MODULE_PREFIX" <<'PY'
import json, os, subprocess, sys

root = os.path.abspath(sys.argv[1])
prefix = sys.argv[2]

def load(path):
    env = dict(os.environ, GOWORK="off")
    out = subprocess.check_output(["go", "mod", "edit", "-json", path], text=True, env=env)
    return json.loads(out)

def rel_for(path):
    if path == prefix:
        return "."
    head = prefix + "/"
    if path.startswith(head):
        return path[len(head):]
    return None

def local_replace(rel):
    if rel == ".":
        return "../"
    return "../" + rel

errors = []
bench_file = os.path.join(root, "bench", "go.mod")
if not os.path.isfile(bench_file):
    print(f"{bench_file}: no bench module to check", file=sys.stderr)
    sys.exit(1)
bench = load(bench_file)
replaces = {}
for rep in bench.get("Replace") or []:
    old = (rep.get("Old") or {}).get("Path")
    new = (rep.get("New") or {}).get("Path") or ""
    if old:
        replaces[old] = new

seen = set()

def visit(path):
    if path in seen:
        return
    rel = rel_for(path)
    if rel is None:
        return
    seen.add(path)
    gomod = os.path.join(root, "go.mod" if rel == "." else os.path.join(rel, "go.mod"))
    display = "go.mod" if rel == "." else rel + "/go.mod"
    if not os.path.isfile(gomod):
        errors.append(
            f"bench/go.mod: {path} is required but {display} is missing; "
            f"add the module and `replace {path} => {local_replace(rel)}`"
        )
        return
    data = load(gomod)
    got = (data.get("Module") or {}).get("Path")
    if got != path:
        errors.append(f"{display}: module path is {got}, want {path}")
        return
    for req in data.get("Require") or []:
        visit(req["Path"])

for req in bench.get("Require") or []:
    visit(req["Path"])

for path in sorted(seen):
    rel = rel_for(path)
    want = local_replace(rel)
    got = replaces.get(path)
    if got is None:
        errors.append(
            f"bench/go.mod: missing replace for {path}; "
            f"add `replace {path} => {want}` so an isolated bench build does not fetch an unpublished version"
        )
        continue
    if os.path.normpath(got) != os.path.normpath(want):
        errors.append(f"bench/go.mod: replace {path} => {got}; want `replace {path} => {want}`")

if errors:
    print("\n".join(errors), file=sys.stderr)
    sys.exit(1)
PY
}

# Replay the bench graph from 4b30aae^. It must fail, naming autolink, and
# pass once that replace is added. A check that accepts the recorded graph
# no longer catches the miss.
replay_bench_replace_fixture() {
	local fixture=scripts/testdata/bench-missing-autolink-replace.txt
	local tmp err
	tmp=$(mktemp -d)
	err=$(mktemp)
	python3 - "$fixture" "$tmp" <<'PY'
import pathlib, sys

spec = pathlib.Path(sys.argv[1]).read_text()
dest = pathlib.Path(sys.argv[2])
name = None
buf = []
sections = {}

def flush():
    if name is not None:
        sections[name] = ("\n".join(buf).strip() + "\n")

for line in spec.splitlines():
    if line.startswith("===== ") and line.endswith(" ====="):
        flush()
        name = line[len("===== "):-len(" =====")]
        buf = []
    elif name is not None:
        buf.append(line)
flush()
if "bench/go.mod" not in sections:
    sys.exit("fixture has no bench/go.mod")
for rel, body in sections.items():
    path = dest.joinpath(*rel.split("/"))
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(body)
PY
	local replay_status=0
	if check_bench_replaces "$tmp" >"$err" 2>&1; then
		echo "check-modules: historical bench graph (4b30aae^) was accepted; it is missing the autolink replace" >&2
		replay_status=1
	elif ! grep -q 'extension/autolink' "$err"; then
		echo "check-modules: historical bench graph failed without naming extension/autolink:" >&2
		cat "$err" >&2
		replay_status=1
	else
		printf '\nreplace github.com/Wenrh2004/mdflow/extension/autolink => ../extension/autolink\n' >>"$tmp/bench/go.mod"
		if ! check_bench_replaces "$tmp" >"$err" 2>&1; then
			echo "check-modules: historical bench graph still failed after adding the autolink replace:" >&2
			cat "$err" >&2
			replay_status=1
		fi
	fi
	rm -rf -- "$tmp"
	rm -f -- "$err"
	return "$replay_status"
}

main() {
	status=0
	versions=""
	for dir in $(published_modules); do
		gomod="$dir/go.mod"
		if go mod edit -json "$gomod" | python3 -c 'import json,sys; sys.exit(1 if json.load(sys.stdin).get("Replace") else 0)'; then :; else
			echo "$gomod: published module has replace directives; use go.work for local development" >&2
			status=1
		fi
		while read -r path version; do
			[ -z "$path" ] && continue
			versions="$versions$version"$'\n'
		done < <(internal_requires "$gomod")
	done

	distinct=$(printf '%s' "$versions" | sort -u | grep -c . || true)
	if [ "$distinct" -gt 1 ]; then
		echo "internal requirements disagree on the mdflow version:" >&2
		printf '%s' "$versions" | sort | uniq -c >&2
		status=1
	fi

	if ! check_bench_replaces "."; then
		status=1
	fi
	if ! replay_bench_replace_fixture; then
		status=1
	fi
	exit $status
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
	main
fi
