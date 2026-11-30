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

`expected-failures.json` lists current misses for this pin. Each entry records
the input, the official expected HTML, and a reason. The conformance test
fails if a listed case starts passing or a new unlisted miss appears.

To refresh the pin, replace `spec.txt` from a newer cmark-gfm tag and update
the tag and commit recorded here. Run the GFM conformance test and rebuild the
expected-failure list from any new misses.
