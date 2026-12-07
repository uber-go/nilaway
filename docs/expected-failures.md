# Expected failures

A tracked reproducer is a small Go package for a known analyzer bug. This check reports whether the package's diagnostics match its expected behavior on two committed revisions. It does not run the fixture code, replace regular tests, or establish that the entire issue is fixed.

## Run locally

From the repository root, with Go installed:

```sh
make expected-failures ARGS='-base main -candidate HEAD'
```

Commit the changes you want to analyze. The command uses the current checkout's harness but runs the analyzers from two temporary Git worktrees. The user's files, index, and branch are not switched. It prints the resolved revisions and Go version. Exit is nonzero for a regression, invalid enrollment, or an invalid comparison. A legitimately empty corpus prints `No tracked reproducers; no comparison.`

## Fixture contract

Use `testdata/expectedfailures/src/go.uber.org/xfail/issue<N>/case.go`, with `package issue<N>`, where `<N>` is the GitHub issue number. Keep just the minimal self-contained reproduction; don't import dependencies or use build constraints or line directives. Put one marker per physical source line with a single diagnostic site in a function body:

- `// xfail:fp`: base incorrectly reports here; the corrected analyzer should not report.
- `// xfail:fn`: base incorrectly misses a finding; the corrected analyzer should report here.

An unmarked or duplicate finding prevents a verdict for that reproducer; other valid results are still reported. Analysis runs with `-group-error-messages=false`, so multiple nil flows reported on the same line count as a duplicate finding; split distinct operations across lines when needed. Failed or incomplete analysis does not count as zero findings. The count in the report is the number of sites with **expected** behavior, not the number of findings.

An established fixture comes from the base revision and is run unchanged on both revisions, even when the candidate edits or deletes it. The report calls out that edit or removal. In-place edits are not supported: the frozen comparison still appears, but the check fails because it did not validate the replacement. A new fixture is run on both sides and is eligible only if both reproduce its documented known failure. If the candidate already makes a new case pass, use an ordinary regression test instead.

## Read the PR check

The **Expected Failures** check compares the PR's proposed merge with that merge's exact `main` parent, using the parent commit's harness and the same frozen fixtures on both sides. This is the event's snapshot; it does not follow a moving `main`. The run needs an available merge result and is subject to normal fork-workflow approval.

Like the Golden Test, the comparison runs with read-only permissions and uploads a report. A separate workflow updates one bot comment with counts and up to ten changed or inconclusive reproducers. If nothing changed, the comment says so without listing individual issues. The **Actions job summary** contains the full report, including unchanged issues and gained/lost lines. If no valid comparison was available, the publisher reports that instead of leaving an earlier verdict. The comment identifies the tested PR head and can lag while a newer check is pending. The publisher is loaded from the default branch, so it won't run until it lands there. It treats the PR run's report as data, not as proof that the PR workflow ran as written.

The check is advisory and does not update tracked issues. Known failures and improvements are normal results. Regressions, invalid enrollments, and errors make the check fail; an incomplete analysis never counts as a fix. A tracked reproduction passing is evidence about that small case only, not a substitute for existing CI or review.

When proposing a fixture, verify the issue is still open with `gh issue view <number> --repo uber-go/nilaway` and reproduce the known failure locally. When a tracked repro passes, add an ordinary analyzer regression test and remove the expected-failure fixture in the same PR or a follow-up. The old frozen fixture still runs when evaluating its removal. Treat a removal without a passing result as an explicit maintainer review decision.
