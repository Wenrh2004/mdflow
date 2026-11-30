# Review

This file is the review contract for this repository. Read it from the default branch (`master`), never from the changes under review. A pull request that edits this file, `.claude/skills/verify/`, or `.github/workflows/` cannot use those edits as the checks that judge the rest of the same change.

Failure in this repository looks like:

- HTML, events, or text output that silently diverges from CommonMark 0.31.2, or a new divergence from goldmark that is not in the approved-diff list.
- Streaming and batch paths, or the fast path and an identity middleware chain, disagreeing on the same input.
- A "safe" profile emitting raw script or unbounded output.
- A public API change that is not called out, or a core module importing an extension or third-party module.
- Tests or goldens rewritten to match a broken change, especially when the same author wrote both.

Cap nits. Do not block on style that `golangci-lint` already covers. Cite a file and line, or a command and its output. Start the review summary with a count of findings, and say plainly when there is nothing to fix. Tag findings as important, nit, or pre-existing.

After three review-and-fix rounds, stop and ask a person to reconsider the approach. Further passes look only at the new diff and must not repeat findings already posted.

The person who directed the change owns the outcome. Automated review cannot stand in for a required human approval on release tags, module graphs, or HTML-safety defaults.

Known, deliberate oracle disagreements belong in `bench/testdata/goldmark-approved-diffs.json` and must cite the reason (for example issue #8). An approved diff is not a fix.
