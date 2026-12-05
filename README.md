# JUnit Flake Ledger

A failed test that passes on a different revision may have been fixed. A pass
and failure on the same revision are stronger evidence of inconsistent
behavior. This local CLI keeps those observations separate and shows where
tests didn't run at all.

## Demo

Requires Go 1.22+ and no external dependencies.

```sh
go build .
./junit-flake-ledger examples/runs.json
./junit-flake-ledger --max-flaky 0 --max-missing 0 examples/runs.json
go test ./...
```

The synthetic checkout suite reports one test with mixed outcomes on revision
`abc123`, one different test recovering on revision `def456`, and one
test/run pair missing. The second command prints the same evidence and exits
1 because both strict thresholds were exceeded.

## Input and interpretation

Provide a JSON array containing runs in execution order, with stable unique IDs
and exact revision strings. File paths are relative to the manifest unless absolute.

```json
[
  {"id":"initial","revision":"abc123","file":"first.xml"},
  {"id":"retry","revision":"abc123","file":"retry.xml"}
]
```

- Use comparable jobs, such as the same OS, feature flags and test selection.
  Same-revision mixed results are evidence, not proof of nondeterminism.
- A case is identified by its exact `classname` and `name`. Duplicate identities
  within one export are errors; use separate exports for retries or matrices.
  Reads `testsuite` or `testsuites` with nested suites. Retry-extension tags
  embedded in a single case are not interpreted.
- Direct failure or error elements count as failures; skipped tests count
  separately. A missing observation means a case present in some supplied
  run was absent in this one. Zero-case exports still appear under
  `run_details`. Completely unseen test identities cannot be inferred.
- Mixed evidence records the first observed pass and first observed failure
  from each mixed revision regardless of order. Cross-revision recovery
  records a fail followed by a pass on a different revision, skipping
  missing/skipped observations when finding the previous result.
- Exit 0: inputs valid and limits met. Exit 1: at least one enabled limit
  exceeded. Exit 2: invalid input or report could not be written. Both
  thresholds are disabled by default. Flags must come before the manifest.

This is a read-only CLI for local files. It does not retry tests, post comments,
change a commit status, or call a CI provider.
