# Official GFM spec fixtures

`spec.txt` is the GitHub Flavored Markdown 0.29 example file from cmark-gfm,
pinned at tag `0.29.0.gfm.13` (commit `587a12bb54d95ac37241377e6ddc93ea0e45439b`).

Source: https://raw.githubusercontent.com/github/cmark-gfm/0.29.0.gfm.13/test/spec.txt

The suite in this tag contains 672 examples. Two task-list examples are marked
`disabled` in the official file and are skipped, leaving 670 cases. Example
numbers follow that file, including the disabled entries, so they can differ
from informal citations. Issue #8 refers to the pipeless table row as example
201; this file numbers it 202. Tests identify cases by markdown, expected HTML,
section, and `start_line` in this pin, not by example number alone.

All 670 enabled examples pass. `expected-failures.json` contains an empty
array. The conformance test flags any new miss or stale entry.

To refresh the pin, replace `spec.txt` from a newer cmark-gfm tag and update
the tag and commit recorded here. Run the GFM conformance test against the
updated examples.
