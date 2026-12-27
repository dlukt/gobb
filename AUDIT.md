# gobb completeness audit

**Baseline:** `a16563d` on `main`

gobb is a working classic forum. The ordinary path from bootstrap to registration, verified login, posting, attachments, search, and profile updates works. The main gaps show up when people need to undo mistakes, when an operator upgrades or recovers an installation, and when a community has enough history to exercise the edges of the UI.

**Release judgment.** Suitable for a small, supervised pilot on a fresh install. Before calling it ready for general self-hosting, close the P1 items below and make the upgrade and restore checks repeatable. For an existing phpBB community, migration tooling is an additional adoption requirement.

## What counts as complete

1. **Members can finish ordinary workflows.** They can join, recover an account, read, post, find content, and correct common publishing mistakes. Advertised navigation leads to working pages.
2. **Staff can operate the board safely.** A moderator can review and act within their delegated scope. A member can change their own contribution without unexpectedly affecting other contributors. An administrator can recover from bad settings, failed operations, and loss of access.
3. **A self-hoster can keep the same board running.** An upgrade preserves content, access, and search. A tested restore brings back the database and matching media. Work per request stays bounded as history grows.
4. **The promised behavior is testable.** Run workflows on both supported databases, include Chromium and plain HTML form paths for key actions, and exercise existing data and partial failures. Use phpBB to evaluate product coverage when a feature affects adoption. Markdown and conversation-style PMs are valid product choices.

## P1 · Fix before general self-hosting

### A1 · The only administrator can demote themselves

**Reproduced on SQLite and PostgreSQL.** In a board with one administrator, changing that account's role to User succeeded and the next request to `/admin` returned HTTP 403. Removing Administrators membership also demotes the account in the service. An operator with server access can bootstrap a new administrator with a different email and username. The current CLI rejects duplicate accounts. [Role changes](internal/admin/groups.go#L950) · [Group removal](internal/admin/groups.go#L885) · [Bootstrap workflow](README.md#bootstrap-the-first-administrator)

**Acceptance.** Preserve at least one usable administrator across role changes, group changes, and account bans. Test simultaneous changes by two admins. Document a recovery path for an existing account when someone loses access.

### A2 · A member's “Delete” action can hide a whole discussion

**Reproduced on both databases.** Alice published a topic, Bob replied, and Alice used the generic **Delete** button on her first post. Bob then got HTTP 404 on the thread. An administrator restored it and Bob's reply reappeared. The spec documents the first-post invariant, and the UI presents the same button for first posts and replies, with immediate submission. A member can hide other people's contributions through an action presented as deleting a single post. [Post action](internal/views/pages/topic.templ#L271) · [First-post deletion](internal/forum/edit.go#L550) · [Documented invariant](docs/SPEC.md#counters-and-invariants)

**Acceptance.** Make the impact explicit and require confirmation. Choose a policy for topics with replies, such as moderator-only whole-topic deletion or a visible placeholder for a withdrawn first post. Test the member and moderator flows with a second author.

### A3 · Published attachments cannot be removed individually

**Reproduced on both databases.** Post editing showed the existing attachment and an **Add attachments** input. The original download continued to work after saving an edit. The service can bind new uploads to an edited post and has no corresponding removal operation for a published attachment. A member or moderator who needs to withdraw a wrong file has to hide the whole post, which can hide the entire thread as in A2. [Edit form](internal/views/pages/edit_post.templ#L61) · [Attachment binding](internal/forum/edit.go#L436)

**Acceptance.** Allow an authorized author or moderator to remove or replace one file while keeping the post and other attachments. Verify that the removed file's direct URL stops serving it and that a storage failure can be retried.

### A4 · Upgrading a populated schema through migration 13 leaves old posts out of search

**Reproduced on both databases.** I put fixtures into the schema-12 state, ran the normal forum migration path, and searched for a term known to appear in two existing posts. The posts survived the upgrade, search returned zero results, and the maintenance rebuild recovered both results. Both migration 13 files create an empty search index and startup applies migrations without a backfill. This applies to installations upgrading from before search was added. A fresh install indexes posts as they are created. [SQLite migration](db/migrations/sqlite/00013_search.sql) · [PostgreSQL migration](db/migrations/postgres/00013_search.sql) · [Startup](cmd/server/main.go#L81) · [Rebuild](internal/search/index.go#L24)

**Acceptance.** Backfill existing rows with a repeatable upgrade step using the normal Markdown-to-text indexer. Keep a populated-schema migration test on both backends. Operators on an affected installation can restore search with **Rebuild search index** under **Admin → Maintenance**.

### A5 · Ordinary signed-in pages do work proportional to notification history

**Confirmed by code inspection.** The shared page renderer computes the navigation badge for signed-in viewers by loading their full notification history, including read entries. It resolves referenced content and builds display rows before counting unread items. The notifications page also builds that list before taking a page slice. Stale entries can trigger individual deletes during an ordinary page render. A query failure in this path can fail the page render. PM inbox and conversation queries likewise load all rows, with additional per-conversation work in the inbox. The growth is visible in the implementation. This audit did not establish a traffic or history size at which response times become unacceptable. [Shared page renderer](internal/http/server.go#L305) · [Notification paging and count](internal/forum/community.go#L358) · [Notification query](db/queries/sqlite/community.sql#L102) · [PM inbox](internal/forum/pm.go#L183) · [PM queries](db/queries/sqlite/pm.sql#L14)

**Acceptance.** Count visible unread notifications without building the history, page histories at the database, and batch content lookups while preserving visibility rules. Add a large seeded history test with an explicit query-count budget. Page the PM inbox and threads while preserving read behavior.

## P2 · Finish incomplete workflows

### A6 · Startup cleanup can lose the record needed to retry a file deletion

**Reproduced on both databases with a simulated disk delete failure.** Cleanup deleted an expired pending attachment's database row before the storage operation failed. Calling cleanup again with healthy storage removed zero files and left the original file on disk. A process interruption between saving a file under its final key and creating its database row can also leave no row to discover. Temporary-file cleanup only handles files with a temporary prefix. [Startup cleanup](cmd/server/main.go#L94) · [Upload and cleanup order](internal/forum/media.go#L433) · [Pending-row deletion](internal/forum/media.go#L692) · [Temporary-file cleanup](internal/storage/storage.go#L205)

**Acceptance.** Retain retriable cleanup state and make unreferenced final files discoverable with a safe age threshold. Verify recovery after a failed delete and after interruption between the file write and database commit.

### A7 · The same search expression has different Boolean meaning on supported databases

**Reproduced on both databases.** With documents containing `penguins`, `penguins and puffins`, and `seals`, the query `penguins OR seals -puffins` returned two matches on SQLite and three on PostgreSQL. SQLite applies exclusions to the full expression. PostgreSQL's native query applied the exclusion within the right-hand branch. Relevance, stemming, and ranking may reasonably vary by backend. The difference here changes which documents qualify. [SQLite query translation](internal/search/search.go#L174) · [PostgreSQL query](db/queries/postgres/search.sql#L32)

**Acceptance.** Specify the Boolean semantics shown to users and run the same fixture tests for exclusions, OR groups, and quoted phrases against both databases.

### A8 · Members navigation advertises a page that returns HTTP 501

**Reproduced on both databases.** The spec explicitly defers the directory and enforcement of `view_members`. The desktop and mobile layouts nonetheless give Members a primary navigation link. [Navigation](internal/views/layouts/base.templ#L70) · [Mobile navigation](internal/views/layouts/base.templ#L137) · [Placeholder route](internal/http/routes.go#L7) · [Scope](docs/SPEC.md#310-administration)

**Acceptance.** Remove the live navigation entry while the directory is deferred, or ship a paginated, searchable directory and enforce `view_members` on its routes.

### A9 · Moderation delegation does not match the written scope

**Confirmed by code inspection.** The spec includes account, email, and IP bans among actions available to forum moderators. Ban creation and revocation actually require the administrator role. Moderators can work the report queue and perform forum-scoped topic actions. They have no restricted ban workflow, so an operator has to handle that escalation. This can be a reasonable authorization policy if the spec and moderation guidance are updated to match. [Moderation specification](docs/SPEC.md#33-moderation) · [Ban routes](internal/http/admin_bans.go#L18) · [Moderator report routes](internal/http/reports.go#L25)

**Acceptance.** Document admin-only bans and the escalation path, or implement a separately granted site-wide permission for authorized staff. A moderator of one forum should receive only the authority the operator intended.

### A10 · Common edits and large-thread moderation have incomplete controls

**Title editing reproduced on both databases.** The existing edit flow updates the opening post's body and has no topic-title field. An author or a moderator cannot correct a typo in the topic title through that flow. **Large-thread gaps confirmed by inspection.** The split chooser is populated only from the current page's replies and labels them by post number. A moderator cannot select replies across pages in one operation. Merging requires entering the destination topic's numeric ID. Admin user listing and search also silently stop at 200 rows, with no way to continue through the result set. [Edit form](internal/views/pages/edit_post.templ#L24) · [Split choices](internal/http/topic.go#L185) · [Merge form](internal/views/pages/topic.templ#L185) · [Admin user queries](db/queries/sqlite/admin.sql#L32)

**Acceptance.** Support topic rename with canonical redirects and reindexing. Give moderators enough context to identify posts, carry a selection across pages, and locate merge destinations by name. Paginate admin user results and expose the total.

## Scope decisions before migrating a phpBB community

| Workflow | Coverage to decide on |
| --- | --- |
| Bring an existing board over | Importing phpBB users, forums, posts, permissions, files and old URLs is future work. Set adoption requirements for identity mapping, passwords or resets, Markdown conversion, and redirects before promising migration. |
| Handle spam and harassment | Post reports and bans exist. Decide whether staff need warnings or first-post approval, and whether members need to block or report private messages. |
| Handle departures and retention | Members can update credentials and profiles, and administrators can revoke sessions and ban accounts. Define a workflow for account closure, export or anonymization, and retention of posts, PMs, audit history, and media. |
| Help readers return | Read state, bookmarks, subscriptions, and in-app notifications exist. Decide whether an unread/new-posts view and email subscription delivery are expected. |
| Support day-to-day participation | Polls, drafts/autosave, a directory, and mention autocomplete are deferred or absent. Prioritize them based on how the intended board is used. |

[gobb v1 scope and deferred work](docs/SPEC.md#14-future-work) · [phpBB feature reference](https://www.phpbb.com/about/features/)

## Verification

| Check | Result |
| --- | --- |
| `make test` | Passed on SQLite. |
| `make test-e2e` | Passed against the production binary on SQLite. |
| `CHROME=/usr/bin/chromium TEST_POSTGRES_URL=… go test -count=1 -p 4 ./...` | Passed with Chromium and a disposable PostgreSQL 19.0 database. This ran the SQLite cases and enabled PostgreSQL-backed cases. |
| Production binary with PostgreSQL and SMTP | The existing end-to-end workflow ran with a disposable PostgreSQL 19.0 database and a local Mailpit SMTP sink. Verification mail, password reset mail, login with the new password, and invalidation of the old session passed. |
| Cold restore into a fresh environment | Stopped each source binary, backed up SQLite with `.backup` or PostgreSQL with `pg_dump`, and restored the database, media directories, and application secret. Both restored binaries preserved a signed-in session, fresh admin login, guest restrictions on a private discussion, full-text matches, a post permalink, and the original attachment bytes. |
| Focused audit probes | Reproduced A1–A4, A6–A8, and the title-editing portion of A10 on both databases using temporary Go test overlays. |
| `go vet ./...` | Passed. |

CI already has meaningful unit, integration, and Chromium coverage. Its production-binary smoke job exercises a fresh SQLite board with development email. The checked-in migration tests check repeated migration on an initialized schema. The PostgreSQL/SMTP and cold-restore workflows were audit-only test overlays. Add permanent cases for populated upgrades, cold restore, access recovery, and file failure, and a production-binary PostgreSQL and SMTP job. [CI](.github/workflows/ci.yml) · [Production workflow](tests/e2e/workflow_test.go#L37) · [Migration tests](internal/database/database_test.go#L50)

The audit used disposable fixtures and local services. Performance under load, assistive-technology compatibility, real-provider mail delivery, live backups during writes, and recovery time on a production-sized installation remain unverified. [Backup and restore instructions](docs/OPERATIONS.md#backups)
