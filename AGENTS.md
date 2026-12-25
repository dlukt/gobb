# Project instructions

- Keep the starter page minimal. Add application routes, data, and interactions when the project requires them.
- Use `cmd/server` for the process entry point, `internal/http` for routing and HTTP behavior, and `internal/views` for server-rendered templ layouts and pages.
- Edit `.templ` sources and regenerate their checked-in Go files with `make generate`. Run `make fmt` before committing source changes.
- Reuse the components under `components` and the semantic values in `assets/css/tokens.css`. Run `make css` with the pinned Tailwind CLI when utility classes change. Keep served assets local.
- Add registry components with `make component NAME="card table"`; see the README for the full workflow. Prefer local components and do not overwrite customized sources without review. For manually edited component JavaScript, run `go tool shadcn-templ bundle` and keep generated browser assets in sync.
- Render normal HTML first. Use the existing Datastar adapter for patch responses and load extensions on pages that use them. Preserve the document nonce and strict Content Security Policy.
- Run `make test` for source changes and `make test-e2e` for startup, route, or embedded asset changes. Use Chromium when checking Datastar or interactive component behavior.
- Follow the README when changing the module path, project title, or environment configuration.

## Pull request and Codex review

For small documentation edits and other small, low-risk changes that are easy to review, commit and push directly to `main`. Start from up-to-date `main`, inspect the diff, run applicable checks, and verify the push.

For all other changes, use one branch and one PR per task and follow the workflow below. For review-only requests, report findings and wait for authorization before editing or posting on the PR.

1. **Open the PR.** Record the starting branch. Run the applicable checks above, inspect the diff, commit only the task changes, push the branch, and open a ready-for-review PR targeting `main`. Include a summary and the test results. Keep all fixes in the same PR and send task changes to `main` through that PR.
2. **Wait for the automatic Codex review.** Record the PR head SHA and the round's start time. Check the PR conversation, submitted reviews, inline threads, and reactions on the PR and the latest review request, with a delay between checks. Count signals from the Codex GitHub app only. 👀 indicates a review in progress. Require an explicit clean review or a fresh Codex 👍 that clearly belongs to the current round on the unchanged head.
3. **Verify every finding.** Check it against the current diff, behavior, and tests. Fix confirmed issues, add regression coverage where applicable, and record the evidence for findings that do not apply. Rerun the affected checks, then commit and push the fixes together. Resolve every outstanding finding before merging.
4. **Request another round.** After every round with findings, even when all were disproved, post one top-level PR comment containing exactly `@codex review`. Use the same request if the automatic review never starts. Record the comment ID, time, and current head SHA, then wait for the review. Wait for any running review to finish before posting another request. Repeat until Codex reports a clean round.
5. **Confirm the reviewed head.** Every push invalidates earlier review results, including a push to resolve merge conflicts. Verify the reviewed SHA when available. Reactions carry no commit ID, so request a fresh review if the review signal cannot be tied to the current round and head. Immediately before merging, recheck threads, findings, required checks, and merge rules. Wait for checks to finish and address failures.
6. **Merge and verify.** Pin the merge to the clean, checked head with `gh pr merge "$pr" --match-head-commit "$reviewed_sha"`, using a merge method allowed by the repo. Review again if the head changes. Verify GitHub reports the PR merged, fetch `origin/main`, and return to the starting branch while preserving unrelated work. If the starting branch is `main`, update it with `git merge --ff-only origin/main`. Report the PR URL, review outcome, checks, merge commit, and current branch.

If review or merge is blocked, leave the PR open and record the PR URL, branch, head SHA, latest review request, outstanding findings, and starting branch so work can resume on the same PR. An interruption, timeout, or review service error leaves the review pending.
