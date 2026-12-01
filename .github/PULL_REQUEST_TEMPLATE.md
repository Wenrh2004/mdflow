## Behavior

Describe the problem and the behavior before and after the change.

## Verification

Identify the commands run (for most changes: `make test`, `make lint`, and the relevant fuzz or differential tests) and their actual results. Do not claim success without that evidence.

## Risk

Low, medium, or high, set from the change rather than the author, and why. Parser, renderer, HTML-safety, or public API changes are at least medium.

## How to revert

How to undo this change (revert the PR, or a documented compatibility note). If it is not safely revertible, say so.
