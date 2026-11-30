# Working on mdflow

A streaming CommonMark 0.31.2 parser for Go. The core module has no third-party or extension dependencies. Extensions live in their own modules; `all` is the umbrella. Event shape follows the pulldown-cmark model.

Before committing, run the `verify` skill in `.claude/skills/verify/`. `REVIEW.md` is the review contract; read it from `master`, not from the branch under review.

Required checks are in the [Testing](README.md#testing) section and the Makefile: `make test`, `make lint`, and `make fuzz` when parse or render behavior changes. Changes that affect HTML output must also keep `go test -count=1 -run Goldmark ./bench` green.

Do not add a `replace` directive to a published module. Do not import `mdflow/extension/<name>` or `mdflow/all` from the core module.
