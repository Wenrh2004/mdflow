---
name: verify
description: Run mdflow verification and report evidence before committing or opening a pull request.
---

# Verify mdflow

Run this skill before committing or opening a pull request. Do not report success without the commands you ran and their actual output.

## Always run

From the repository root:

```sh
make test
make lint
```

If the change touches parsing, rendering, extensions, or HTML safety, also run:

```sh
make fuzz
go test -count=1 -run Goldmark ./bench
```

`make test` already includes the goldmark CommonMark differential in the `bench` module. The explicit `-run Goldmark` command is for a tighter loop while iterating.

## Rules

- Show the command and the result. A bare "tests passed" is not evidence.
- If a check fails, fix the code, not the check, unless the check itself is wrong.
- Do not skip a failing test, add a sleep, or retry until it passes. If you cannot find the root cause after three attempts, stop and bring in a person. Write down what failed.
- Do not edit `REVIEW.md`, this skill, or `.github/workflows/` in the same change that those files are meant to judge. If a check must change, split that into its own change and say why.
- Do not add a new goldmark approved-diff entry to silence a regression. An entry needs a reason, usually an issue, and is a recorded deviation, not a fix.
- Inspect tests and fixtures you wrote for this change, especially when you also wrote the production code they cover.
