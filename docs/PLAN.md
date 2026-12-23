# gobb — Implementation Plan

**Status:** Active
**Last updated:** 2026-12-22
**Spec:** [docs/SPEC.md](SPEC.md)

This is the working checklist for implementing gobb. It exists so work can resume
cleanly if a session is lost. Keep it current as you go.

## How to use this plan

1. Read `docs/SPEC.md`, `AGENTS.md`, and `README.md` before starting work.
2. Work through the current milestone top to bottom unless a dependency forces a
   different order. Do not start the next milestone until the current milestone's
   exit criteria have been verified, unless a note says otherwise.
3. **Check a task box only after the work is actually present and its listed
   verification has passed.** Do not tick boxes for partial or uncommitted ideas.
   Use `- [x]` for done, leave `- [ ]` for not done, and add a short
   `> Note:` line beneath a task when a decision, deviation, or blocker matters.
4. After completing a **task**:
   - Run the relevant formatter/tests/build command.
   - Change its `- [ ]` to `- [x]`.
   - Update the **Current position** section.
   - Append a dated line to the **Progress log**.
5. After completing a **milestone**:
   - Verify every task in the milestone is checked.
   - Run the milestone's exit commands.
   - Check the milestone's completion checkbox.
   - Update **Current position** to the next milestone/task.
   - Append a dated summary (what changed, test results, next step) to the
     **Progress log**.
6. **On resume after a lost/interrupted session:**
   - Read **Current position**, the **Progress log**, and `git status` / `git diff`.
   - Treat checked tasks as done only if the corresponding files exist and tests
     still pass. If a checked item is missing or broken, uncheck it and note why
     in the progress log.
   - Continue from the first unchecked task in the current milestone.
7. If implementation reveals a gap or change in `docs/SPEC.md`, update the spec
   first (or in the same change) and note it in the progress log. Do not silently
   diverge from the spec.
8. Update `Last updated` at the top whenever you edit this file.

## Current position

- **Completed milestones:** M0, M1, M2, M3, M4, M5, M6
- **Current milestone:** none — all milestones complete
- **Next task:** none — v1.0 release-ready
- **Blocked:** none
- **Working tree at last update:** M6 task 6.6 complete: all release gates
  passed (`make fmt`, `make generate`, `make sqlc`, `make css`, `make test`,
  uncached full suite with Chromium, `make test-e2e`, and uncached full
  PostgreSQL 19.0 suite with Chromium); M6 and all plan tasks are checked and
  release-readiness notes are recorded in the progress log.

## Acceptance/verification commands (reference)

These commands are expected to exist or be added by M1:

| Command | Purpose |
| --- | --- |
| `make generate` | Regenerate templ (and generated Go files) |
| `make sqlc` | Regenerate sqlc packages (added in M1) |
| `make fmt` | Format templ + Go sources |
| `make test` | Generate + run Go unit/integration tests |
| `make test-e2e` | Build and smoke-test production binary |
| `make css` | Rebuild committed Tailwind stylesheet |
| `TEST_POSTGRES_URL=... go test ./...` | Run store integration tests against PostgreSQL 19+ |
| `go tool sqlc generate` | Direct sqlc generation check |

---

## M0 — Specification and decisions

**Milestone checkbox:**

- [x] M0 complete — spec written and decisions agreed

### Tasks

- [x] 0.1 Draft `docs/SPEC.md` covering vision, features, routes, domain model,
  DB architecture, security, testing, and milestones.
- [x] 0.2 Resolve stack decisions: templ + Datastar, sqlc + pgx + modernc SQLite,
  goose migrations, `deicod/auth` v1.4.1, Markdown-only v1, single-tenant.
- [x] 0.3 Resolve product decisions: verification gating default, posts-only
  reports, PostgreSQL 19+ baseline, CLI-only admin bootstrap.
- [x] 0.4 Create `docs/PLAN.md` with milestones, checkboxes, and resume
  instructions.

**Exit criteria:** `docs/SPEC.md` and `docs/PLAN.md` exist and agree with each
other.

---

## M1 — Foundation

**Goal:** A buildable, tested skeleton with config, dual-database connections,
migrations/seeding, auth adapter, admin CLI, and base UI/routing.

**Milestone checkbox:**

- [x] M1 complete — all tasks checked and exit criteria verified

### Tasks

- [x] **1.1 Pin dependencies and tooling**
  - Add `github.com/deicod/auth` v1.4.1, `github.com/jackc/pgx/v5`,
    `modernc.org/sqlite`, `github.com/pressly/goose/v3`, Markdown + sanitizer
    packages (`yuin/goldmark`, `microcosm-cc/bluemonday`), and pin `sqlc` as a Go
    tool in `go.mod`.
  - Add/update `Makefile` targets: `sqlc`, migration-related helper if useful, and
    ensure `make generate`, `make test`, `make test-e2e` still work.
  - Verify: `go mod tidy`, `make test`, `make test-e2e`.
  > Note: `tools.go` (`//go:build tools`) temporarily pins library imports so
  > `go mod tidy` keeps them before application packages import them. Go module
  > language version is now 1.27.5 (required by `deicod/auth` v1.4.1); sqlc
  > v1.31.1 is pinned via the `tool` directive and `make sqlc` runs
  > `go tool sqlc generate`. No `sqlc.yaml` yet (task 1.3).

- [x] **1.2 Configuration and startup wiring**
  - Implement `internal/config` for all `docs/SPEC.md` §9 env vars (`ADDR`,
    `BASE_URL`, `DATABASE_DRIVER`, `DATABASE_URL`, `DATA_DIR`, `APP_SECRET`,
    `AUTO_MIGRATE`, SMTP vars, `MAX_UPLOAD_BYTES`, `TRUSTED_PROXIES`,
    `LOG_LEVEL`).
  - Fail fast on invalid config, create/validate `DATA_DIR` permissions, generate
    and persist `APP_SECRET` if absent.
  - Keep graceful shutdown and close DB/auth resources cleanly in `cmd/server`.
  - Verify: unit tests for config validation/secret persistence; server starts
    with defaults.
  > Note: DB/auth resources do not exist yet; signal-driven graceful shutdown is
  > implemented now and resource closers are attached when 1.3/1.5 add them.
  > `DATA_DIR` must be owner-only (0700); startup fails fast otherwise. E2E test
  > uses an isolated temporary `DATA_DIR`.

- [x] **1.3 Database connections and migrations**
  - Implement SQLite connection (`modernc.org/sqlite`) with WAL,
    `foreign_keys=ON`, `busy_timeout=5000`, `synchronous=NORMAL`, default single
    connection; Postgres connection via `pgxpool` targeting PostgreSQL 19+.
  - Initialize `deicod/auth` first via `NewManagementServiceWithMailer` so auth
    tables/migrations exist; then run embedded goose forum migrations after
    (respect `AUTO_MIGRATE`; add a `migrate` utility/mode if useful).
  - Add initial `db/schema/{postgres,sqlite}.sql`, `db/queries/{postgres,sqlite}/`,
    `sqlc.yaml` defining `internal/db/postgres` and `internal/db/sqlite`, plus
    shared `internal/store` interfaces and `internal/store/{postgres,sqlite}`
    implementations for the initial schema (system tables needed for seeding:
    `site_settings`, `groups`, `global_permissions`, `audit_log`; extend as later
    milestones require).
  - Add SQLite + Postgres store integration test harness (`TEST_POSTGRES_URL`,
    shared behavior suite; document Postgres setup, e.g. compose file or env).
  - Verify: migrations from empty DB on both SQLite and Postgres; `make sqlc`
    produces clean diff; store integration suite passes on SQLite (and Postgres
    when URL is provided).
  > Note: initial migration covers `site_settings`, `groups`,
  > `global_permissions`, `audit_log` only (no `user_groups` yet). Postgres
  > integration verified locally against PostgreSQL 18.7; target/CI baseline
  > remains 19+ and `compose.yaml` uses `postgres:19`. A separate migrate CLI
  > mode is not added yet; `AUTO_MIGRATE` startup path is wired.

- [x] **1.4 System seeding**
  - Idempotent startup seeding of system groups (Guests, Registered, Moderators,
    Administrators), default global permissions (Guests/Registered defaults),
    default site settings, and default forum permission defaults.
  - Ensure seeding runs after auth + forum migrations and is safe on every start.
  - Verify: integration test runs seed twice with no duplicates; fresh DB has
    expected system rows.
  > Note: default global permissions seeded as Guests=`search`;
  > Registered/Moderators/Administrators=`view_members`, `search`, `use_pm`.
  > Default forum permission templates are exported from `internal/seed` for M2.
  > Initial default settings cover site name/tagline, registration/verification
  > toggles, and topics/posts pagination; further defaults land with task 1.8.

- [x] **1.5 Auth adapter (cookies, CSRF, mailer, middleware)**
  - Implement `internal/auth` around `auth.ManagementService`: cookie session
    adapter (`HttpOnly`, `SameSite=Lax`, `Secure` when HTTPS, `__Host-` where
    applicable), logout/clear, viewer middleware, and CSRF signed double-submit
    cookie + hidden form token using `APP_SECRET`.
  - Implement custom `email.Sender` with templ email templates; development
    mailer logs verification/reset links when SMTP is unset; never log tokens in
    normal/production logging.
  - Add request middleware to load viewer, enforce bans/verification hooks (full
    gating in M3), and preserve existing document nonce/CSP.
  - Verify: tests for cookie flags, CSRF accept/reject, mailer capture/dev
    behavior, middleware viewer injection.
  > Note: `__Host-` prefix is used for both session and CSRF cookies when
  > `BASE_URL` is HTTPS. CSRF accepts hidden `csrf_token` form fields (including
  > multipart) or `X-CSRF-Token`, validates Origin/Referer when present, and never
  > accepts query-string tokens. The ban hook is wired through the adapter and
  > reserved for M4; the verification-required hook reads the seeded
  > `verification.require_email` setting in `cmd/server`.

- [x] **1.6 `create-admin` CLI**
  - Add CLI command (e.g. `server create-admin`) with interactive username/email/
    password prompts (hidden password) and flags/env options for automation.
  - Uses auth service to create a verified account, promote to `admin`, ensure
    Administrators group membership, and write an audit entry. Clear errors for
    duplicate email/username; mark email verified using the auth extension flow.
  - Verify: CLI integration tests for interactive/flag paths, duplicate failure,
    role+group+audit state.
  > Note: Flags are `--username`, `--email`, `--password` with automation env
  > fallbacks `ADMIN_USERNAME`, `ADMIN_EMAIL`, `ADMIN_PASSWORD` (env values are
  > never used as flag usage defaults). Verification uses a capturing mail
  > sender plus `VerifyEmail`; the temporary registration session is revoked.
  > Added `user_groups` via migration `00002_user_groups` with store
  > `EnsureUserGroup`/`ListUserGroups` operations. Role promotion, group
  > membership, `admin.create` audit insertion, and session revocation run in
  > one auth-bound SQL transaction; failures after registration remove the new
  > account so the command can be retried.

- [x] **1.7 Base layout, navigation, and routes**
  - Add base templ layout/navigation shell using existing shadcn-templ components
    and tokens; add needed local components via `make component` (e.g. input,
    label, alert/card as needed) and rebuild CSS with `make css`.
  - Wire top-level HTTP server: `/`, `/healthz` (DB ping readiness), static
    assets, flash messages, 404/500 pages, and route scaffolding for upcoming
    auth/forum/admin sections.
  - Verify: `make generate`, `make css`, `make test`, `make test-e2e`; server
    renders empty board shell and health endpoint.
  > Note: Added local shadcn-templ `card`, `alert`, `input`, `label` (and the
  > registry's `aspectratio` dependency) with rebuilt `ui.css`. Base layout has
  > responsive primary navigation driven by viewer state, signed HttpOnly flash
  > cookies, and an unverified-email notice. `/healthz` pings the configured
  > database with a 2s timeout and returns 503 when unavailable. Custom 404/500
  > error pages and panic recovery are wired. Planned public/account/moderation
  > and `/admin` routes are registered as 501 placeholders; non-admins receive
  > 403 from admin stubs. Canonical slug route segments are captured whole for
  > parsing by later feature handlers.

- [x] **1.8 Defaults decision pass**
  - Explore and finalize defaults listed in `docs/SPEC.md` §13 (pagination, ranks,
    flood/edit windows, upload/avatar/signature limits, locale/timezone, search
    limits).
  - Record chosen values in `docs/SPEC.md` and encode defaults in site settings/
    config seeds as appropriate.
  - Verify: `docs/SPEC.md` updated; defaults reflected in code/tests.
  > Note: §13 is now finalized with documented defaults; most are seeded in
  > `internal/seed.DefaultSettings`, including auth/upload rate limits to cover
  > §10. Default rank titles/thresholds are exported as
  > `internal/seed.DefaultRanks` for M4 rank seeding/CRUD. Seed tests pin the
  > documented settings and pin documented rank titles/thresholds.

- [x] **1.9 Foundation exit verification and handoff**
  - Run `make fmt`, `make generate`, `make sqlc`, `make css`, `make test`,
    `make test-e2e`, and Postgres store tests if available.
  - Ensure `README.md` documents setup/dev/test/config changes introduced in M1.
  - Append M1 summary to progress log and update **Current position** to M2.
  > Note: README updated with the M1 foundation overview, system seeding and
  > migration startup behavior, PostgreSQL test invocation, and project layout
  > entries. Verification passed on SQLite and against local PostgreSQL 18.7
  > (`TEST_POSTGRES_URL`); CI/production baseline remains PostgreSQL 19+.

### Exit criteria

- Fresh SQLite database starts with system seed data and no errors.
- PostgreSQL 19+ test database passes the same migration/store tests.
- `server create-admin` can bootstrap a verified admin and `/healthz` is healthy.
- `make test` and `make test-e2e` pass; base layout renders.
- Defaults are documented in the spec.

---

## M2 — Read board

**Goal:** Browse categories, forums, topics, and posts with permissions and
pagination; render Markdown safely.

**Milestone checkbox:**

- [x] M2 complete — all tasks checked and exit criteria verified

### Tasks

- [x] **2.1 Board schema, migrations, sqlc, and stores**
  - Add forum-owned tables for board browsing: `user_profiles`/`user_settings`
    (minimal), `categories`, `forums`, `topics`, `posts`, `post_revisions`,
    `forum_permissions`, and related indexes/constraints from SPEC §8.
  - Implement dialect queries/store methods needed for read paths and permission
    checks (category/forum lists, topic list with pinned/last-post ordering,
    topic + posts pagination, slug lookup).
  - Verify: integration tests on SQLite + Postgres; permission fixtures.
  > Note: Added `00003_board.sql` migrations and schema snapshots for both
  > dialects. Stores cover profile/settings ensure+get, category/forum/topic/post
  > creation and ID/slug lookups, forum/category/forum-permission lists, topic
  > pinned-then-last-post pagination and counts, non-deleted chronological post
  > pagination and counts, post revisions, and forum permission ensure/has/list.
  > `ListForums` orders by category position then forum position. Shared store
  > integration suite exercises ordering, pagination, soft-delete/merge
  > exclusion, slug lookups, uniqueness errors, and guest/registered permission
  > fixtures. Verified on SQLite and local PostgreSQL 18.7 (baseline remains
  > PostgreSQL 19+).

- [x] **2.2 Permission resolution and guards**
  - Implement effective forum permission resolution (union over viewer groups +
    Guests anonymous; admin bypass) and central authorization helpers.
  - Apply `view` filtering to category/forum/topic queries and handlers.
  - Verify: table-driven permission matrix tests (guest/registered/custom/
    moderator/admin, private forums).
  > Note: Added `internal/forum` with a central `Authorizer` (union of viewer
  > group permissions, Guests group for anonymous viewers, admin role bypass,
  > hidden-category exclusion) and a `Service` whose category/forum/topic/post
  > read methods hide inaccessible resources as `store.ErrNotFound`; deleted
  > topic/post lookups are hidden from regular viewers and allowed for
  > moderators/admins (moderator list placeholders remain M4). Added
  > `ListForumPermissionsByGroup` store queries and HTTP lookup/permission guard
  > helpers for upcoming page handlers. Permission-matrix and read-filtering
  > tests run on SQLite and PostgreSQL.

- [x] **2.3 Markdown renderer and sanitizer**
  - Implement `internal/markdown`: Goldmark GFM (raw HTML off) + strict
    sanitizer allowlist, safe link handling, mention-safe extension point,
    plain-text extraction for future search.
  - Render stored/sample post content safely in topic view.
  - Verify: XSS/HTML sanitization unit tests; allowed constructs render.
  > Note: Goldmark table alignment uses `align` attributes rather than inline
  > styles so the strict allowlist never needs `style`. External links get
  > `rel="nofollow ugc noopener"` and `target="_blank"`; images allow
  > http(s)/relative URLs only. Mentions link after sanitization through
  > `WithMentionResolver` using the auth username rules and validated
  > site-relative hrefs. `partials.Markdown` renders Markdown source and
  > `partials.MarkdownHTML` defensively re-sanitizes cached `body_html`; the
  > topic view route itself lands in task 2.5. Removed the now-redundant
  > `tools.go` pin file after importing goldmark/bluemonday directly.

- [x] **2.4 Board index and category/forum pages**
  - Implement `/` board index showing visible categories/forums, counters, last
    post summary, breadcrumbs.
  - Implement category page and `/f/{id}-{slug}` forum topic list with pinned then
    recent ordering, columns (title, author, replies, views, last post),
    pagination (`?page=`), canonical slug redirect (301).
  - Verify: handler tests for visibility, pagination, empty states; browser smoke.
  > Note: Added `LookupUsernames` store/sqlc read-only queries (auth-owned
  > `users` table now mirrored in schema snapshots for codegen only) to render
  > author/last-poster names. Canonical category/forum redirects preserve query
  > strings and run only after visibility checks. Missing/invalid `?page=` values
  > normalize to page 1; positive out-of-range pages return 404. The router now
  > dispatches matched requests through `ServeMux.ServeHTTP` so `Request.PathValue`
  > works for `{idSlug}` handlers.

- [x] **2.5 Topic view and post permalinks**
  - Implement `/t/{id}-{slug}` topic view with chronological posts, author panel
    (avatar initials fallback, username, rank placeholder, post count, joined),
    pagination, post anchors, breadcrumbs, locked/pinned indicators.
  - Implement `/p/{id}` permalink redirect to canonical topic page + anchor and
    canonical slug redirects for topics/forums/categories.
  - Verify: handler tests including permission denied, deleted/hidden content,
    pagination bounds, redirects.
  > Note: Added read-only author summary and visible-posts-before queries for
  > both dialects. Author rank labels are derived from the documented default
  > thresholds as a placeholder until M4 rank CRUD; post count comes from
  > `user_profiles` and joined date from the auth-owned `users` row. Topic
  > pagination uses `pagination.posts_per_page` and clamps authenticated
  > `user_settings.posts_per_page` overrides to the configured min/max bounds.
  > Post permalinks resolve to the canonical topic page (accounting for
  > non-deleted posts and clamping deleted-post targets to the visible page
  > range) plus `#post-{id}` with a non-cacheable 302 redirect because page size
  > can vary by viewer. Debounced `topics.view_count` increments are deferred to
  > task 3.5 alongside read-state tracking.

- [x] **2.6 M2 verification and handoff**
  - Add fixtures/test helpers for seeded board content (test-only/dev helpers; no
    production board seeding).
  - Run `make fmt`, `make generate`, `make sqlc`, `make css`, `make test`,
    `make test-e2e`, Postgres store tests if available.
  - Update progress log and **Current position** to M3.
  > Note: Added test-only `internal/testboard` with deterministic categories,
  > forums, permissions, users/viewers, topics, posts, and consistent
  > counters/last-post pointers; board HTTP tests now reuse it. Added SQLite and
  > PostgreSQL fixture tests plus a seed regression test proving production
  > seeding creates no categories/forums. No production board seeding added.
  > Verification included `make fmt`, `make generate`, `make sqlc`,
  > `make css`, `make test`, `make test-e2e`, `go vet ./...`, and full
  > `TEST_POSTGRES_URL=... go test -count=1 ./...` on local PostgreSQL 18.7 and
  > PostgreSQL 19.0.

### Exit criteria

- Guests can browse public categories/forums/topics; private forums return 404/
  forbidden appropriately.
- Markdown content renders safely with XSS tests passing.
- Pagination and canonical redirects work.
- Both database suites pass.

---

## M3 — Write and identity

**Goal:** Complete account flows and posting/editing basics with verification
gating, read tracking, and profiles.

**Milestone checkbox:**

- [x] M3 complete — all tasks checked and exit criteria verified

### Tasks

- [x] **3.1 Account routes and forms**
  - Implement HTML form handlers + templates for register, login, logout,
    verify-email confirmation page/POST, resend-verification, forgot/reset
    password, email change initiate/confirm, and change password.
  - Wire `auth.ManagementService` methods, CSRF, rate-limit hooks, flash messages,
    and safe error rendering (no token leakage).
  - Apply `require_email_verification` write gating from SPEC §3.4 (unverified
    can browse/settings/bookmarks/resend; writes/PM/reports/uploads blocked).
  - Verify: auth integration + handler tests, including cookie/session behavior
    and password-change session revocation redirect to login.
  > Note: Account pages are rendered under `internal/views/pages/account.templ`
  > with `private, no-store` caching; email-change links confirm at
  > `/settings/account?token=...` via a hidden-token POST form and still work
  > when signed out. Registration/login best-effort ensure profile, settings,
  > and Registered group rows; forgot/reset share the password-reset rate-limit
  > hook. Resend-verification, email-change initiation, and change-password also
  > call the hook using new documented defaults in SPEC §13
  > (`rate_limit.verification_resend_per_hour`,
  > `rate_limit.email_change_per_hour`, `rate_limit.change_password_per_minute`);
  > keys scope authenticated viewers by user ID and anonymous viewers by IP
  > (trusted-proxy extraction remains M6). A nil `RateLimiter` allows all
  > requests until M6 installs the default; write/PM scaffold routes enforce the
  > verification guard (bookmarks, subscriptions, settings, and resend remain
  > available while unverified). Verified with account handler/flow tests on
  > both SQLite and PostgreSQL, full `go test ./...`, `go vet`, and
  > `make test-e2e`.

- [x] **3.2 Profiles and preferences**
  - Implement public profile `/u/{id}-{username}` (bio, location, website,
    signature, counts, join date; recent content respecting permissions) and
    settings pages (profile/signature, notification prefs, timezone/theme/
    posts-per-page).
  - Store sanitized Markdown signatures; render signatures under posts.
  - Verify: handler/store tests; XSS tests for profile/signature fields.
  > Note: Added migration `00004_profile_signatures` with `signature_html`
  > (sanitized Markdown cache, re-sanitized on render), documented in SPEC §8.
  > Public profiles show public fields/counts/join date and up to five recent
  > topics/posts filtered through central forum visibility; deleted/merged
  > content is excluded. Settings store timezone/theme/posts-per-page at
  > `/settings/profile` and notification toggles at
  > `/settings/notifications` (POST added to SPEC §4). Settings save atomically
  > updates profile + settings; theme applies to `<html>` and timezone to date
  > formatting. Unverified accounts may manage settings; website URLs are
  > validated http(s), profile fields bounded (SPEC §13 note), and signatures
  > render safely under posts and on profiles. Verified with store/handler/XSS
  > tests on SQLite + PostgreSQL, `make test`, `make test-e2e`, and `go vet`.

- [x] **3.3 Topic and reply write flows**
  - Implement new topic form (`/new-topic?forum=`) and create topic POST with
    first post, post numbering, forum/topic counters/last-post pointers in one
    transaction; reply form/POST with counter/last-post updates, locked/archived
    checks, quote prefill (`?quote=postID`).
  - Add `/markdown/preview` sanitized fragment endpoint with CSRF and rate limit.
  - Enforce verification/permission checks and flood-control hook.
  - Verify: concurrent/sequential post number tests, counter invariant tests,
    permission/verification gating tests, browser test for preview/quote.
  > Note: Added unique topic slug generation with collision suffixes,
  > transactional post allocation (`topics.next_post_number` atomic update and
  > forum/topic/user counter and last-post pointer updates), Markdown quote
  > prefill with hidden quote target, forum archive and topic lock checks, and
  > viewer-aware reply controls on topic pages. Added `rate_limit.markdown_preview_per_minute`
  > (default 60, documented in SPEC §13) and `posting.flood_interval_seconds`
  > hooks via `Config.RateLimiter`; preview supports plain form posts, Datastar
  > outer patches, and JSON signal payloads with CSRF. Title/body bounds are
  > documented in SPEC §3.2. Verified with sequential/concurrent post-number and
  > counter tests on SQLite and PostgreSQL, HTTP permission/verification/flood/
  > preview/XSS tests, a Chromium preview/quote browser test, `go vet ./...`,
  > `make test`, `make test-e2e`, and full PostgreSQL-backed test runs.

- [x] **3.4 Edit, revisions, soft delete**
  - Implement edit own post (moderator edit hooks later), revision snapshot,
    edit count/timestamp, and soft-delete own post with counter/last-post
    recomputation; first-post deletion soft-deletes topic.
  - Verify: transaction tests for edit/delete/revision/counters; handler tests.
  > Note: Added `/posts/{id}/edit` GET/POST and `/posts/{id}/delete` POST with
  > ownership/moderator/verification checks revalidated inside write
  > transactions (with shared authorization/policy row locks on PostgreSQL),
  > `posting.edit_window_minutes` enforcement (0 unlimited), pre-edit body
  > snapshots in `post_revisions`, edit reason/metadata, bounded sanitized
  > moderator-only revision history on the edit form, and transactional audit
  > entries for moderator edits/deletes/overrides. Soft delete
  > marks the post deleted; deleting a topic's first post also soft-deletes the
  > topic while retaining non-deleted replies for future restore, recomputes
  > topic/forum counters and last-post pointers by `(post_at, post_id)`/post
  > number, and adjusts author profile counts without changing their
  > `last_active_at`. Added dual-dialect sqlc queries and SQLite/PostgreSQL
  > service tests for sequential/concurrent edits, window expiry, moderator
  > override, counter/pointer invariants and last-active preservation, plus
  > HTTP/admin/unverified/CSRF/revision-history tests. Verified with `go vet
  > ./...`, `make test`, `make test-e2e`, and full PostgreSQL-backed
  > `TEST_POSTGRES_URL=... go test -count=1 ./...`.

- [x] **3.5 Read/unread state**
  - Implement `topic_reads`/`forum_reads` updates on topic view, debounced
    `topics.view_count` increments, unread indicators on board/forum lists,
    mark-forum-read, and mark-all-read actions.
  - Verify: store/service tests for unread logic and mark-read; handler tests.
  > Note: Added `00005_read_state` migrations and dual-dialect read queries/store
  > methods. Effective topic read marks use the later of `topic_reads` and
  > `forum_reads`; viewing a topic records the last visible post on the page and
  > a read timestamp bounded to observed page activity (topic snapshot on the
  > last page, last displayed post on earlier pages) so later pages and
  > concurrent replies stay unread. Mark-forum-read/mark-all-read update
  > `forum_reads` inside transactions after visibility checks (mark-all-read
  > covers visible forums only). `topics.view_count` increments are debounced
  > for 15 minutes per topic and viewer (authenticated user ID, or an anonymous
  > HttpOnly `gobb_guest` session cookie for guests) in a bounded in-process
  > cache and never update `updated_at`; concurrent callers wait for and retry
  > failed in-flight increments. Added `POST /forums/mark-all-read` alongside
  > `POST /forums/{id}/mark-read`, unread badges on board/category/forum pages,
  > and CSRF-protected mark-read forms available to unverified signed-in users.
  > Verified with SQLite + PostgreSQL store/service/handler tests including
  > unread transitions, per-user isolation, monotonic/tie-broken marks,
  > debounce/concurrent view increments and failure retry, mark-all rollback,
  > HEAD non-mutation, hidden-resource 404s, guest/CSRF rejection, and
  > unverified access.

- [x] **3.6 M3 verification and handoff**
  - Run full formatting/generation/test gates incl. browser tests where available,
    SQLite + Postgres store suite.
  - Update progress log and **Current position** to M4.
  > Note: Verified M3 exit criteria across account, profile, posting, editing/
  > deletion, and read-state flows. `make fmt`, `make generate`, `make sqlc`,
  > `make css`, `go vet ./...`, `make test`, `make test-e2e`, uncached SQLite
  > `go test -count=1 ./...` (including Chromium browser tests), and uncached
  > PostgreSQL-backed `TEST_POSTGRES_URL=... go test -count=1 ./...` all passed.

### Exit criteria

- A new user can register, verify (or resend), log in, complete profile, create a
  topic/reply, edit, delete, quote, preview Markdown, and track read state.
- Verification gating matches spec.
- Auth/store/browser tests pass on both database suites.

---

## M4 — Moderation and administration

**Goal:** Admin panel, groups/ACL management, moderation actions, reports, bans,
audit logging.

**Milestone checkbox:**

- [x] M4 complete — all tasks checked and exit criteria verified

### Tasks

- [x] **4.1 Admin panel shell and access control**
  - Implement `/admin` layout/navigation and admin authorization (auth role
    `admin`; audit every admin action).
  - Verify: non-admin access denied; CSRF enforced; admin layouts render.
  > Note: Added a dedicated admin layout/navigation with dashboard and managed
  > section shell placeholders for all SPEC admin routes. Every `/admin` route
  > (including protected descendants/root POST fallbacks) enforces the auth
  > `admin` role, and admin POSTs remain covered by the global CSRF middleware.
  > Added `admin.RequireAdmin` and `admin.RecordAudit`, which revalidates the
  > admin role from the caller's store/transaction, writes JSON metadata, and
  > rejects stale or demoted admins; no mutating admin features exist yet, so
  > future admin mutations must call it inside their mutation transaction.
  > Verified with SQLite + PostgreSQL HTTP/audit tests for access denial, CSRF
  > rejection/acceptance, layout/navigation rendering and active state, audit
  > serialization/rollback/stale-role rejection, plus full test gates.

- [x] **4.2 Categories and forums management**
  - CRUD, reorder, nest subforums, delete guards (non-empty/cycle protection),
    archive behavior; seed permission defaults on create.
  - Verify: service/handler tests; browser admin CRUD smoke.
  > Note: Added category/forum admin routes, form/list pages, store update/
  > delete/lock/count queries, and `admin.BoardService` CRUD with sibling
  > reordering, two-level subforum nesting with cycle/depth guards, non-empty
  > category/forum delete guards (counting retained topics), archive toggling,
  > public default permission seeding vs private forums, and per-action audit
  > entries. Public boards order/indent subforums and include parent forum
  > breadcrumbs (including new-topic/edit-post pages). Hardened write locking
  > to revalidate permissions, visibility, lock state, and archive state under
  > topic → forum → category transaction locks; admin forum operations use
  > forum → category lock ordering with retries for concurrent structure
  > changes. Verified with SQLite + PostgreSQL service/handler/store tests,
  > concurrent Postgres archive/visibility/cross-category regression tests, a
  > Chromium admin CRUD browser smoke, and full test/e2e gates.

- [x] **4.3 Groups and permissions management**
  - Group CRUD/membership, global permissions, per-forum permission matrix UI;
    sync auth role admin ↔ Administrators group via auth transaction facilities.
  - Verify: permission resolution tests after changes; transaction tests.
  > Note: Added `/admin/groups` CRUD/edit screens, membership add/remove,
  > global permission editing, and a per-forum permission matrix with stale
  > forum-set detection. Custom/system group rules protect system slugs/deletion
  > and enforce case-insensitive unique names via migration `00006`. Membership
  > and auth role changes (both directions) run in auth transactions with
  > audit entries, stale-admin revalidation, and DB triggers proving rollback.
  > Global permission resolution was added to `forum.Authorizer`; forum write
  > transactions now revalidate viewers to prevent stale-admin bypasses. Seed
  > defaults apply global permissions only on system-group creation so admin
  > revocations persist, and a persisted initialization marker keeps explicit
  > Registered membership removals across later logins. Postgres locking uses
  > category coverage → forum →
  > group order for matrix updates with concurrency tests for stale creation,
  > new-category creation, forum reordering, and concurrent membership removals.
  > Permission forms reject unsupported/malformed/oversized submissions and
  > require form markers before replacing grants. Verified with SQLite and
  > PostgreSQL service/store/HTTP/forum tests, `make fmt`, `make generate`,
  > `make sqlc`, `make css`, `go vet ./...`, `make test`, and `make test-e2e`.

- [x] **4.4 User administration, ranks, bans**
  - Admin user search/list/detail, username updates, role updates, session
    revocation, group assignments, bans/unbans (user/email/optional IP) with
    session revocation and login/session/post blocking; ban expiry.
  - Rank CRUD and user rank assignment/display.
  - Verify: tests for ban enforcement, role/group sync, admin user actions.
  > Note: Added migration `00008` (`ranks`, `bans`, and an internal
  > `admin_locks` ban gate), dual-dialect queries/store methods, admin services,
  > routes, and pages for `/admin/users`, `/admin/ranks`, and `/admin/bans`.
  > User detail supports search, profile/group detail, username updates, auth
  > role + Administrators sync, session revocation, group add/remove, and
  > direct user bans; all mutations are audited in the same transaction with
  > deterministic account locks for concurrent renames. Ranks are seeded once
  > (admin edits/deletions preserved by a persisted marker), CRUD-managed with
  > audit entries, and resolved by threshold on topic authors and public
  > profiles. Bans support user/email/IP identifiers, expiry, revocation,
  > immediate auth session revocation, audit entries, and login/session/post
  > blocking; login finalization and ban creation serialize on the ban gate,
  > and forum write transactions revalidate refreshed email + client IP.
  > Trusted-proxy client IP resolution handles repeated forwarding headers and
  > is wired through both the auth adapter and HTTP handlers. Verified with
  > SQLite and PostgreSQL service/store/HTTP/forum tests (including ban
  > enforcement, race/deadlock regressions, trusted proxies, and rank display),
  > `make fmt`, `make generate`, `make sqlc`, `make css`, `go vet ./...`,
  > `make test`, `make test-e2e`, race-targeted tests, and full PostgreSQL
  > test runs on local PostgreSQL 18.7 (baseline remains 19+).

- [x] **4.5 Moderation actions**
  - Pin/unpin, lock/unlock, move, soft-delete/restore topics/posts, split/merge
    topics with renumbering/redirect/counter/search updates and audit log.
  - Verify: transaction tests for move/split/merge counters, post_number rules,
    permissions; handler/browser tests.
  > Note: Added moderation service methods and audited `/mod/topics/{id}/{pin,
  > unpin,lock,unlock,move,delete,restore,split,merge}` plus `/mod/posts/{id}/
  > {delete,restore}` routes and `TopicData`/forum moderation forms. Actions
  > revalidate the viewer and forum permissions (including both source and
  > destination forums) inside category → topic(s) → forum(s) → post locks with
  > retries on concurrent structure changes. Move updates every post's
  > denormalized forum ID, resolves slug collisions in the destination, records
  > `moved_from_forum_id`, and recomputes both forums. Split preserves the first
  > selected post's author as the new topic author, renumbers split targets
  > 1..N while leaving source post-number gaps, keeps source `next_post_number`,
  > and adjusts topic/user counters. Merge moves all source post rows (including
  > deleted placeholders) into the target, renumbers both target and appended
  > posts contiguously through temporary negative ranges to preserve uniqueness
  > on both dialects, keeps the source as a merged redirect, and recomputes
  > topic/forum/user counters and pointers. Moderators now see deleted topic and
  > post placeholders with restore controls; merged source links redirect to
  > the target. Moderation requires both `view` and `moderate`; topic/forum
  > last-post pointers use the latest creation time so appending older merged
  > posts cannot regress activity/unread state; topic page and post-list reads
  > revalidate slug/forum/moved-from placement and each post's forum after
  > loading so concurrent moves to restricted forums cannot leak content;
  > merged targets cannot be archived; post-restore redirects use the
  > post-aware paginated permalink. Merge renumbering uses per-row disjoint
  > temporary negative numbers to avoid unique-constraint collisions regardless
  > of creation order, including real split-numbering gaps. Search index
  > maintenance is intentionally wired in M5 task 5.3
  > together with the dialect search tables/service created there (none exist
  > yet); all moderation mutations already update the denormalized
  > topic/forum/deleted state transactionally for those index hooks. Verified
  > with SQLite + PostgreSQL service transaction tests for counters, pointers,
  > post_number rules, permissions, audit rollback, and HTTP/CSRF/unverified
  > tests plus a Chromium moderation browser test. Running `make fmt`,
  > `make generate`, `make sqlc`, `make css`, `go vet ./...`,
  > `git diff --check`, `make test`, `make test-e2e`, and full PostgreSQL-backed
  > `TEST_POSTGRES_URL=... go test -count=1 ./...` all passed.

- [x] **4.6 Reports and audit log**
  - Post report submit form/endpoint; mod report queue resolve/dismiss; audit log
    page/filtering; include actor/target/metadata.
  - Verify: tests for report status transitions and permission checks.
  > Note: Added migration `00009` (`reports`, post-only target check, one-way
  > open → resolved/dismissed resolution) with dual-dialect permission-scoped
  > report/audit queries and stores plus shared SQLite/PostgreSQL store tests.
  > Report submission requires verified write access, forum visibility, a live
  > target post, and the `rate_limit.report_per_hour` hook; topic pages expose a
  > CSRF-protected report form and moderator report-queue link. `/mod/reports`
  > filters by status and paginates in SQL while requiring both `view` and
  > `moderate` on the target post's current visible forum, with the current
  > database admin role checked inside the permission-scoped query;
  > `/mod/reports/{id}/resolve` resolves/dismisses atomically with audit entries,
  > authorizes before disclosing closed-report status, and follows the target
  > post's current forum (including after moves and on deleted targets).
  > `/admin/reports` mirrors the queue for administrators. `/admin/audit`
  > provides literal actor/action/target-type/target-id substring filters,
  > pagination, actor links, escaped/pretty metadata, and full
  > actor/target/forum/timestamp display with database-role revalidation and
  > consistent count/page snapshots. Report rate-limit hook tests cover
  > rejections; installing the production limiter remains task 6.1. Datastar
  > report-resolution dialogs remain with the task 4.8 browser/interaction
  > gate. Verified with SQLite + PostgreSQL store/service/HTTP tests (including
  > concurrent resolution, moderator/admin demotion races, audit rollback,
  > closed-report authorization, and multi-page filter links), `make fmt`,
  > `make generate`, `make sqlc`, `make css`, `go vet ./...`, `make test`,
  > `make test-e2e`, and full PostgreSQL-backed test runs. Next: M4 task 4.7.

- [x] **4.7 Site settings and maintenance placeholders**
  - Admin settings form for site name/tagline, registration toggle, verification
    requirement, page sizes, upload limits, edit window, flood-control intervals,
    Markdown options.
  - Add settings validation/persistence.
  - Verify: settings change tests take effect in handlers/services.
  > Note: Added `internal/admin/settings.go` + `/admin/settings` GET/POST form
  > covering all §13 settings (identity, registration/verification,
  > pagination, posting/flood windows, rate limits, uploads/profiles, locale,
  > search, and five new `markdown.*` options seeded by default). Settings
  > updates validate all fields with per-field errors, persist changed keys
  > atomically with `admin.settings.update` audit metadata (previous/updated),
  > revalidate the database admin role, and serialize through migration `00010`
  > + `LockSettingsGate` so concurrent updates cannot merge into invalid state.
  > Invalid persisted settings still render in the form with field errors for
  > correction. Stored post/signature HTML keeps the canonical full Markdown
  > render while display/preview/excerpts filter by current Markdown options
  > (including linkification unwrapping), so toggles hide/restore content
  > consistently. `/admin/maintenance` remains a guarded GET/POST 501 placeholder
  > for task 5.5. Verified with SQLite + PostgreSQL service/HTTP/concurrency/
  > rollback/recovery tests, settings-effect checks in handlers/services,
  > `make fmt`, `make generate`, `make sqlc`, `go vet ./...`, `git diff --check`,
  > `make test`, `make test-e2e`, and full PostgreSQL-backed test runs.
  > Next: M4 task 4.8.

- [x] **4.8 M4 verification and handoff**
  - Run full gates + browser tests for mod dialogs/actions; update docs if admin
    routes change; update progress log and **Current position** to M5.
  > Note: Added progressive report-resolution confirmation dialogs for open
  > reports on `/mod/reports` and `/admin/reports` using the local dialog
  > component (portal, focus/ARIA lifecycle, cancel/close, `noscript` plain-form
  > fallback). Dialog forms submit through Datastar; resolve/dismiss endpoints
  > detect Datastar requests and return SSE `#report-queue` patches with notices,
  > while non-Datastar POSTs keep PRG redirects. Added HTTP coverage for dialog
  > markup, SSE patch/notice/conflict handling and SQLite/PostgreSQL state, plus a
  > Chromium browser test for dialog open/ARIA/focus/cancel and both resolve and
  > dismiss patches with zero CSP violations. Admin/mod routes unchanged. Verified
  > with `make fmt`, `make generate`, `make sqlc`, `make css`, `go vet ./...`,
  > `git diff --check`, `make test` (Chromium included), `make test-e2e`, and full
  > PostgreSQL-backed `TEST_POSTGRES_URL=... go test -count=1 ./...` (local
  > PostgreSQL 18.7; baseline remains 19+).

### Exit criteria

- Admin can configure board structure, groups, users, settings, ranks, bans.
- Moderators can perform all listed actions with audit entries and correct
  counters/permissions.
- Reports flow works; all tests pass on both DBs.

---

## M5 — Community features

**Goal:** Subscriptions, bookmarks, notifications, PMs, search, attachments,
avatars, maintenance jobs.

**Milestone checkbox:**

- [x] M5 complete — all tasks checked and exit criteria verified

### Tasks

- [x] **5.1 Subscriptions, bookmarks, notifications**
  - Implement topic/forum subscriptions, bookmarks, `@username` linking/
    detection, in-app notification creation (reply/quote/mention/PM/moderation),
    notification list, unread badge, mark-read/mark-all-read; auto-subscribe own
    preference.
  - Verify: notification selection/dedup tests, permission filtering, browser
    badge/toggle tests.
  > Note: Added migration `00011_community` (topic/forum subscriptions,
  > bookmarks, notifications), dual-dialect sqlc queries/stores with shared
  > store tests, and `internal/forum/community.go` for toggles, saved lists,
  > mention-resolved Markdown/preview linking, auto-subscribe-own, preference-
  > driven reply/quote/mention/new-topic notifications with per-post dedup,
  > moderation notifications (including move/split/merge with subscription/
  > bookmark migration), and a transactional PM notification helper (PM
  > participant visibility enforcement lands with the PM schema in 5.2).
  > Added `/bookmarks`, `/subscriptions`, `/notifications`, mark-read/mark-all,
  > topic bookmark/subscribe and forum subscribe POST endpoints with CSRF/auth/
  > unverified support, permission/deleted-content filtering, nav unread badge,
  > and Datastar SSE fragment patches. Added service, HTTP, and Chromium
  > badge/toggle/read tests; verified with `make fmt`, `make generate`,
  > `make sqlc`, `make css`, `go vet ./...`, `git diff --check`, `make test`,
  > `make test-e2e`, and PostgreSQL-backed tests (local PostgreSQL 18.7).
  > Next: M5 task 5.2.

- [x] **5.2 Private messages**
  - Implement conversation/message model, inbox/conversation views, compose/reply,
    participants-only access, unread tracking, message soft-delete, `use_pm`
    permission, verification gating, PM notifications.
  - Verify: store/handler tests for participant isolation, unread counts, XSS
    sanitization.
  > Note: Added migration `00012_private_messages` (`pm_conversations`,
  > `pm_participants`, `pm_messages`), dual-dialect sqlc queries/stores with
  > participant-scoped reads and soft-delete sender checks, and
  > `internal/forum/pm.go` with subject/body/recipient validation, multi-recipient
  > compose, reply, inbox/sent summaries with unread counts and last-message
  > previews, mark-read on view bounded to loaded messages, sender soft-delete
  > within `posting.edit_window_minutes` (`0` unlimited), `use_pm` and recipient
  > permission checks, and `notify_pm`-honoring notifications. Added
  > `/messages`, `/messages/new`, `/messages/{id}`, replies, and
  > `POST /messages/{id}/messages/{messageID}/delete` routes/pages, sanitized
  > Markdown body storage/rendering with mention linking, escaped subjects, and
  > participant-filtered PM notification links with stale cleanup. Added
  > SQLite/PostgreSQL store and HTTP tests covering participant isolation (even
  > for administrators), unread counts, compose/reply/delete, edit-window expiry,
  > rate-limit hook, `use_pm`/verification gating, and XSS sanitization. Updated
  > SPEC route list. Verified with `make fmt`, `make generate`, `make sqlc`,
  > `make css`, `go vet ./...`, `git diff --check`, `make test`, `make test-e2e`,
  > and PostgreSQL-backed tests. Next: M5 task 5.3.

- [x] **5.3 Search**
  - Implement search service + dialect indexes: PostgreSQL `tsvector`/GIN
    `websearch_to_tsquery`, SQLite FTS5 (verify FTS5 in pinned modernc SQLite; use
    fallback only if needed), transactional index updates on post write/delete/
    restore, permission-filtered search, filters (forum/author), relevance/recency
    sort, pagination, rate limit.
  - Add rebuild search index maintenance action.
  - Verify: both-dialect search tests incl. permission filtering/deleted posts;
    XSS/query bounds.
  > Note: Added migration `00013_search` and dual-dialect indexes (`post_search`
  > with weighted generated `tsv` + GIN on PostgreSQL, FTS5 `unicode61` with
  > BM25 on SQLite; verified FTS5 in the pinned modernc SQLite build, no
  > fallback needed). Added `internal/search` query normalization/bounded FTS5
  > translation, safe `<mark>` excerpts, and transactional index sync/rebuild;
  > wired index updates through topic/reply create, edit, owner/moderator delete,
  > restore, move, split, merge, and topic delete/restore. Added permission-
  > filtered `/search` with forum/author filters, relevance/recent sort,
  > configured query bounds/page size/excerpt length, rate-limit hook, escaped
  > excerpts/query, and an audited admin `/admin/maintenance` search-index
  > rebuild action (remaining maintenance actions land in 5.5). Added unit,
  > shared store, forum, admin, HTTP, and maintenance tests on SQLite and
  > PostgreSQL. Verified with `make fmt`, `make generate`, `make sqlc`, `make css`,
  > `go vet ./...`, `git diff --check`, `make test`, `make test-e2e`, and full
  > PostgreSQL-backed tests (local PostgreSQL 18.7). Next: M5 task 5.4.

- [x] **5.4 Attachments and avatars**
  - Implement local disk storage (`DATA_DIR`), upload validation (sniffing,
    allowlist, size/dimension limits, re-encode images where possible, checksum,
    random keys, orphan cleanup), post attachment binding/download with permission
    checks, inline image rendering, attachment cards.
  - Implement avatar upload/process/serve (`/avatars/{userID}`), initials
    fallback; gated by verification/upload permissions.
  - Verify: upload security/access-control tests; private-forum attachment denial;
    browser upload test if feasible.
  > Note: Added migration `00014_attachments`, dual-dialect attachment/avatar
  > queries and stores, and `internal/storage` with path-safe atomic local disk
  > storage under `DATA_DIR`. Added content-sniffed upload validation for JPEG,
  > PNG, GIF, WebP, PDF, plain text, and ZIP with size/source-dimension limits,
  > image re-encoding (WebP/GIF avatars normalized to bounded PNG), SHA-256
  > checksums, random keys, pending uploads, startup temp cleanup, and 24h
  > orphan cleanup. Wired multipart topic/reply/edit attachment binding
  > transactionally with attach-permission checks and per-post limits,
  > permission-checked `/attachments/{id}` downloads (inline safe images,
  > attachment cards, nosniff/Content-Disposition), topic rendering, and
  > profile/topic avatars with `/avatars/{userID}` stored-image serving plus
  > generated initials SVG fallback. Gated uploads by verification, forum
  > `attach` permission, and the upload rate-limit hook. Added storage, shared
  > store (SQLite + PostgreSQL), forum media, HTTP access-control, and Chromium
  > browser upload tests. Verified with `make fmt`, `make generate`, `make sqlc`,
  > `make css`, `go vet ./...`, `git diff --check`, `make test`, `make test-e2e`,
  > and full PostgreSQL-backed tests. Next: M5 task 5.5.

- [x] **5.5 Maintenance and counters**
  - Implement/admin maintenance actions: recount forum/topic/user counters, rebuild
    search index, clean orphan uploads; verify counters/pointers consistent after
    moderation flows.
  - Verify: tests that deliberately corrupt counters/pointers then rebuild.
  > Note: Added dual-dialect store support for enumerating all topics/user
  > profiles and recomputing user live post/topic counts, exported shared forum
  > recount helpers, and implemented audited admin maintenance actions
  > `RecountCounters` and `CleanupOrphanUploads` beside search-index rebuild.
  > Wired `/admin/maintenance/counters/recount` and
  > `/admin/maintenance/uploads/cleanup` forms/handlers with media configured
  > from the HTTP server. Added SQLite/PostgreSQL store, admin service, and HTTP
  > tests that corrupt forum/topic/user counters and pointers then rebuild,
  > verify orphan upload row/file cleanup leaves recent/bound uploads intact,
  > and confirm counters/pointers stay unchanged when recounting after
  > move/split/merge/delete/restore moderation flows. Verified with `make fmt`,
  > `make generate`, `make sqlc`, `make css`, `go vet ./...`,
  > `git diff --check`, `make test`, `make test-e2e`, and full
  > PostgreSQL-backed tests (local PostgreSQL 18.7). Next: M5 task 5.6.

- [x] **5.6 M5 verification and handoff**
  - Run full gates incl. browser tests; update progress log and **Current
    position** to M6.
  > Note: Verified M5 exit criteria with `make fmt`, `make generate`,
  > `make sqlc`, `make css`, `go vet ./...`, `git diff --check`, `make test`,
  > `make test-e2e`, full uncached `TEST_POSTGRES_URL=... go test -count=1 ./...`
  > on SQLite and local PostgreSQL 18.7, and all 20 Chromium browser tests.
  > Updated plan to M6.

### Exit criteria

- Subscriptions/bookmarks/notifications/PMs/search/attachments/avatars work with
  permission and verification enforcement.
- Search and uploads are covered by security tests on both database suites.

---

## M6 — Hardening and release readiness

**Goal:** Security/UX polish, rate limiting, accessibility, CI/Postgres coverage,
docs, final verification.

**Milestone checkbox:**

- [x] M6 complete — all tasks checked and exit criteria verified

### Tasks

- [x] **6.1 Rate limiting and abuse controls**
  - Implement configurable/in-process rate limits for auth sensitive actions,
    search, posting flood control, uploads, reports; trusted proxy IP handling.
  - Verify: tests for limits and proxy trust configuration.
  > Note: Added `internal/ratelimit` fixed-window per-key limiter with periodic
  > expired-key pruning and zero-value safety. `internal/http.newHandler`
  > installs it when `Config.RateLimiter` is nil and `cmd/server` passes an
  > explicit instance; all existing settings-backed hooks (auth flows, search,
  > posting flood, uploads, reports, PM, preview) now enforce in production.
  > Added fake-clock limiter unit tests (window reset, denial does not extend,
  > key/setting isolation, context cancellation, pruning, concurrency), a
  > trusted/untrusted proxy rate-limit key test, default-installer test, and a
  > production `cmd/server` test that trusts `127.0.0.1/32` and verifies
  > forwarded-IP buckets plus 429/Retry-After. Verified with `make test`,
  > `make test-e2e`, `go vet ./...`, `git diff --check`, and full PostgreSQL
  > test suite.

- [x] **6.2 Security review and hardening**
  - Review CSP/nonce usage, cookie flags, CSRF coverage on every POST, authorization
    on all fragment/attachment/admin endpoints, upload serving headers, token
    logging redaction, ban enforcement, open redirect/header injection risks.
  - Add/fix regression tests for findings.
  - Verify: security test suite passes; no known high-risk findings.
  > Note: Reviewed CSP/nonce usage, cookie flags, CSRF coverage, fragment/
  > attachment/admin authorization, upload headers, token logging, bans, and
  > redirect/header handling; no high-risk findings remained. Hardened the
  > medium finding that unauthenticated multipart bodies were parsed with the
  > full upload budget before auth by scoping the large multipart cap to
  > authenticated write-capable viewers; blocked active email/IP bans at
  > registration; added `Strict-Transport-Security` when `BASE_URL` is HTTPS;
  > marked authenticated HTML `private, no-store`; switched the HTTPS guest
  > view cookie to the `__Host-` prefix; rejected scheme-relative/backslash/
  > control-char URLs in Markdown; and dropped unsafe control characters from
  > canonical redirect queries. Added regression tests for each fix plus
  > filename header-injection sanitization; existing token/error and
  > authorization suites remain green. Verified with `make test`,
  > `make test-e2e`, `go vet ./...`, `git diff --check`, and full
  > PostgreSQL-backed tests.

- [x] **6.3 UI, responsive, and accessibility polish**
  - Complete responsive mobile nav/topic cards, light/dark persistence, keyboard/
    focus/dialog accessibility, error/empty/loading states, reduced motion.
  - Verify: browser tests; manual/automated accessibility checks where available.
  > Note: Added a secure-prefixed theme preference cookie synced with user
  > settings, login/registration, profile updates, and a header cycle toggle;
  > made guest/user theme selection persistent across reloads. Fixed missing
  > global `box-sizing: border-box` that caused mobile horizontal overflow,
  > added a fixed mobile bottom nav with unread notification badges plus a
  > mobile header menu, and rendered topic lists as cards below `md`. Added
  > reduced-motion overrides for all transitions/animations, dialog
  > `aria-modal="true"`, `role="alert"` field errors, and Datastar loading/
  > disabled/`aria-busy` states for previews, bookmark/subscription toggles,
  > notification actions, and report dialogs. Added HTTP and Chromium tests for
  > theme persistence, responsive layout/overflow, reduced motion, accessible
  > form-control names, and dialog Tab trap/Escape/focus-return behavior.

- [x] **6.4 End-to-end and CI coverage**
  - Extend production binary e2e smoke (SQLite): create-admin, register/verify,
    login, create topic/reply/edit, moderate, search, upload/download, settings.
  - Ensure Postgres 19+ CI/integration job documented and passing.
  - Verify: `make test`, `make test-e2e`, Postgres suite.
  > Note: Added a production-binary workflow test covering create-admin,
  > administrator login/settings, category/forum creation, registration with
  > development verification link, logout/login, topic creation with attachment
  > upload and guest download, reply creation/edit, moderation pin, search of
  > edited content, and member account/profile settings. Added
  > `.github/workflows/ci.yml` with SQLite/Chromium/e2e and PostgreSQL 19 jobs
  > plus README CI documentation. Verified with `make fmt`, `go vet ./...`,
  > `git diff --check`, `make test`, `make test-e2e`, and uncached full
  > `TEST_POSTGRES_URL` suite against PostgreSQL 19.0. Next: M6 task 6.5.

- [x] **6.5 Documentation and deployment notes**
  - Update README for configuration, create-admin, SQLite/Postgres requirements
    (PG 19+), backups, SMTP, uploads, trusted proxies, security notes.
  - Ensure `docs/SPEC.md` and `docs/PLAN.md` reflect final implementation.
  - Verify: docs accurate against binary behavior.
  > Note: Reworked README around the final feature set and added configuration
  > notes, reverse-proxy/public-origin guidance, SQLite/PostgreSQL 19+
  > requirements, backup/restore procedures, upgrade/migration behavior, SMTP,
  > upload/avatar validation and limits, trusted-proxy resolution details,
  > maintenance actions, and security notes (headers/CSP, cookies/HSTS, CSRF,
  > caching, token logging, rate limits, secrets/permissions). Reconciled
  > `docs/SPEC.md` with final behavior: implemented status, `/members` 501
  > placeholder/reserved permission, two-level forum archive/delete rules,
  > `/theme` route, actual Datastar enhancements, architecture listing,
  > `WithTx` signature, always-on auth migrations plus `AUTO_MIGRATE` forum
  > migrations (no `migrate` subcommand), forward-only upgrades/backup notes,
  > env/SMTP/proxy behavior, exact security policy/headers/cache behavior,
  > test/CI coverage, section 13 defaults, and future work. Verified against
  > `cmd/server`, `internal/config`, `internal/auth`, `internal/http`,
  > `internal/forum`, `internal/admin`, `internal/storage`, `internal/clientip`,
  > `internal/ratelimit`, migrations/schema, Makefile, and CI workflow; ran
  > `go vet ./...`, `make test`, `make test-e2e`, and `git diff --check`. Next:
  > M6 task 6.6.

- [x] **6.6 Release verification**
  - Run every gate: `make fmt`, `make generate`, `make sqlc`, `make css`,
    `make test`, `make test-e2e`, Postgres store/CI tests, browser tests with
    Chromium.
  - Update progress log, check M6 complete, and record release-readiness notes.
  > Note: Ran all gates: `make fmt`, `make generate`, `make sqlc`, and `make css`
  > (Tailwind CSS v4.3.5 locally; generated CSS unchanged from the committed
  > v4.3.4 output); `go vet ./...` and `git diff --check`; `make test` followed by
  > an uncached `CHROME=/usr/bin/chromium go test -count=1 ./...`; `make test-e2e`
  > (production binary workflow/smoke); and an uncached full suite against a
  > disposable `postgres:19` container (PostgreSQL 19.0,
  > `TEST_POSTGRES_URL=... CHROME=/usr/bin/chromium go test -count=1 ./...`). All
  > packages and browser tests passed on SQLite and PostgreSQL. Release-readiness
  > notes: SQLite + PostgreSQL 19.0 + Chromium + e2e matrix is green and matches
  > `.github/workflows/ci.yml`; security/rate-limit/accessibility work is
  > complete (6.1–6.3) with no known high-risk findings; documentation matches
  > binary behavior; known documented limitations are the reserved `/members`
  > placeholder, development mailer logging tokens when SMTP is unconfigured
  > (production must configure SMTP), process-local rate limits, and no
  > standalone migrate CLI (forward-only migrations run at startup or via
  > external goose). M6 complete; v1.0 is release-ready.

### Exit criteria

- All security/rate-limit/accessibility checks completed and documented.
- Full test matrix (SQLite + Postgres 19+, browser + e2e) passes.
- Documentation matches behavior; no unchecked tasks remain.

---

## Progress log

Append newest entries at the bottom. Keep entries short: date, session/agent if
known, what changed, verification run, next step.

- **2026-12-15** — Drafted `docs/SPEC.md`; resolved stack/product decisions
  (deicod/auth v1.4.1, dual SQLite/Postgres 19+, goose, verification gating,
  posts-only reports, CLI admin bootstrap). Created `docs/PLAN.md` with milestones
  M0–M6 and resume instructions. M0 complete. Verification: docs review only; no
  code yet. Next: M1 task 1.1.
- **2026-12-15** — M1 task 1.1 complete. Added and pinned `deicod/auth` v1.4.1,
  pgx/v5 v5.13.0, modernc SQLite v1.64.0, goose v3.30.2, goldmark v1.8.7,
  bluemonday v1.0.27, and sqlc v1.31.1 as a Go tool; added `make sqlc`; added
  `tools.go` for pre-import dependency pinning. Go version bumped to 1.27.5.
  Verification: `go mod tidy`, `go tool sqlc version`, `make test`,
  `make test-e2e` all passed. Next: M1 task 1.2.
- **2026-12-15** — M1 task 1.2 complete. Added `internal/config` with full env
  parsing/validation, `DATA_DIR` creation/writability/permission checks,
  persistent owner-only `APP_SECRET` generation, and base URL parsing shared
  with `internal/http`; wired `cmd/server` to config and added signal-driven
  graceful shutdown; updated README env docs and `.gitignore`; added config and
  startup tests; made e2e use an isolated data dir. Verification: `make fmt`,
  `make test`, `make test-e2e` passed. Next: M1 task 1.3.
- **2026-12-15** — M1 task 1.3 complete. Added dual-dialect SQLite/PG connection
  code (`internal/database`), auth-first initialization (`internal/auth`),
  embedded goose migrations (`db`), sqlc config/generated packages and initial
  system schema (`site_settings`, `groups`, `global_permissions`, `audit_log`),
  shared store interfaces + SQLite/Postgres implementations with transaction
  support, shared store behavior suite + `internal/testdb` isolation harness,
  `compose.yaml` PG19 service and README DB test docs; wired auth/DB/migrations
  into `cmd/server` with closers. Verification: `go mod tidy`, `make fmt`,
  `make sqlc`, `make test`, `make test-e2e` passed; store/database tests also
  passed against local PostgreSQL 18.7 via `TEST_POSTGRES_URL`. Next: M1 task
  1.4.
- **2026-12-15** — M1 task 1.4 complete. Added `internal/seed` with idempotent
  transactional seeding of system groups, global permissions, and default site
  settings; wired seeding into `cmd/server` after auth + forum migrations;
  added SQLite/Postgres seed integration tests covering repeat runs and
  preservation of admin-edited settings. Verification: `make fmt`, `make test`,
  `make test-e2e`, and seed/store/database tests with `TEST_POSTGRES_URL` all
  passed. Next: M1 task 1.5.
- **2026-12-15** — M1 task 1.5 complete. Added `internal/auth` cookie session
  adapter, signed double-submit CSRF middleware with hidden form partial and
  Origin/Referer checks, viewer context/middleware with ban and verification
  hooks, custom templ transactional mailer with SMTP/dev logging paths, and
  wired the adapter into `internal/http` and `cmd/server` (including LOG_LEVEL
  logger and verification setting hook). Added tests for cookie/CSRF flags,
  accept/reject and multipart flows, mailer templates/dev logging, viewer
  injection/bans/invalid sessions, logout revocation, and HTTP middleware/CSP
  preservation. Verification: `make fmt`, `make test`, `make test-e2e`, and
  `go vet ./...` passed. Next: M1 task 1.6.
- **2026-12-16** — M1 task 1.6 complete. Added `server create-admin` with
  interactive hidden-password prompts, `--username`/`--email`/`--password`
  flags, and `ADMIN_USERNAME`/`ADMIN_EMAIL`/`ADMIN_PASSWORD` env fallbacks;
  added `internal/admin` creator using a token-capturing mailer, `VerifyEmail`
  verification flow, admin role promotion, Administrators membership, and an
  `admin.create` audit entry in one auth-bound SQL transaction (with cleanup on
  failure); added `user_groups` migration/schema/queries/store methods with
  dual-dialect store tests; added CLI integration tests (flags, env, interactive
  validation/reprompt, duplicates, usage/output redaction, failure rollback) and
  an e2e production-binary `create-admin` smoke test; documented the CLI in
  README.
  Verification: `make fmt`, `make generate`, `make sqlc`, `make test`,
  `make test-e2e` passed; admin/store/database/seed tests also passed against
  local PostgreSQL via `TEST_POSTGRES_URL`. Next: M1 task 1.7.
- **2026-12-16** — M1 task 1.7 complete. Added local shadcn-templ components
  (`card`, `alert`, `input`, `label`, plus `aspectratio` dependency) and rebuilt
  Tailwind CSS; replaced the starter page with a base layout/navigation shell
  (viewer-aware nav, skip link, site settings, unverified notice), empty board
  shell, signed flash cookie messages, custom 404/500 pages with panic recovery,
  DB-ping `/healthz` readiness with 503 responses, and scaffolded routes for
  upcoming public/account/moderation/admin sections (admin stubs guarded by
  admin role). Added HTTP/layout/readiness/error/flash/route tests and extended
  the e2e smoke test for the empty board shell and 404 page. Verification:
  `make fmt`, `make generate`, `make css`, `make test`, `make test-e2e` passed.
  Next: M1 task 1.8.
- **2026-12-16** — M1 task 1.8 complete. Finalized `docs/SPEC.md` §13 defaults
  for pagination bounds, default ranks, posting flood/edit windows, auth/
  upload/report/PM/search rate limits, attachment/avatar/signature limits,
  locale/timezone/date display, and search bounds/excerpts. Added all default
  settings to `internal/seed.DefaultSettings` and exported
  `internal/seed.DefaultRanks`; extended seed tests to pin documented values and
  check rank/setting consistency. Verification: `make fmt`, `make generate`,
  `make test`, `make test-e2e` passed. Next: M1 task 1.9.
- **2026-12-16** — M1 task 1.9 complete; M1 Foundation complete. Ran full
  verification: `make fmt`, `make generate`, `make sqlc`, `make css` (no
  generated diff), `make test`, `make test-e2e`, and
  `TEST_POSTGRES_URL=... go test ./...` all passed (PostgreSQL 18.7 locally;
  baseline remains 19+). Extended README with foundation overview, migration/
  seeding startup behavior, PostgreSQL test commands, and project layout
  entries. Foundation exit criteria verified: fresh SQLite startup seeds system
  data, e2e smoke covers empty board shell and `create-admin`, `/healthz` is
  healthy, both database suites pass, and §13 defaults are documented. Next:
  M2 task 2.1.
- **2026-12-16** — M2 task 2.1 complete. Added dual-dialect board migrations and
  schema snapshots (`user_profiles`, `user_settings`, `categories`, `forums`,
  `forum_permissions`, `topics`, `posts`, `post_revisions`) with indexes/
  constraints; added sqlc board queries and shared store methods for profile/
  settings defaults, category/forum/topic/post creation, ID/slug lookup,
  pinned-then-last-post topic and chronological post pagination/counts,
  post revisions, and forum permission checks; extended the shared store suite
  with board/permission fixtures. Verification: `make fmt`, `make generate`,
  `make sqlc`, `make test`, `make test-e2e`, and full Postgres-backed store/full
  test run passed. Next: M2 task 2.2.
- **2026-12-16** — M2 task 2.2 complete. Added `internal/forum` central
  authorization with effective forum permission resolution (union of viewer
  groups, Guests group for anonymous visitors, admin role bypass) and
  viewer-filtered category/forum/topic/post read services that hide inaccessible
  and deleted content; added `ListForumPermissionsByGroup` store queries,
  shared store tests, table-driven permission-matrix and visibility tests on
  SQLite and PostgreSQL, and HTTP lookup/permission guards for page handlers.
  Verification: `make fmt`, `make sqlc`, `make test`, `make test-e2e`, and full
  `TEST_POSTGRES_URL=... go test ./...` passed. Next: M2 task 2.3.
- **2026-12-16** — M2 task 2.3 complete. Added `internal/markdown` with Goldmark
  GFM (raw HTML disabled), strict bluemonday allowlist, external-link
  `rel`/`target` handling, http(s)/relative image policy, post-sanitization
  mention resolver extension point validated against auth username rules, and
  plain-text extraction for future search. Added defensive
  `partials.Markdown`/`partials.MarkdownHTML` components (re-sanitizing cached
  `body_html`), `.markdown-body` styles, README layout entry, and unit tests for
  allowed constructs, XSS payloads, stored HTML, mentions, and plain text;
  removed redundant `tools.go` now that markdown libraries are imported
  directly. Verification: `make fmt`, `make generate`, `make css` (no
  generated diff), `make test`, `make test-e2e`, and `go vet ./...` passed.
  Next: M2 task 2.4.
- **2026-12-16** — M2 task 2.4 complete. Implemented the `/` board index,
  `/c/{id}-{slug}` category pages, and `/f/{id}-{slug}` forum topic lists with
  visibility filtering, breadcrumbs, counters, last-post summaries, pinned-then
  recent topic ordering, columns for author/replies/views/last post,
  prev/next pagination, canonical slug 301 redirects preserving query strings,
  and empty states. Added read-only `LookupUsernames` sqlc/store queries for
  both dialects (with shared store coverage) and fixed router path-value
  dispatch for `{idSlug}` handlers. Added handler tests for visibility,
  redirects, pagination bounds, empty states, and HTML escaping plus a Chromium
  browser smoke test covering board → forum → page 2 → category navigation.
  Verification: `make fmt`, `make sqlc`, `make css`, `make test`,
  `make test-e2e`, `go vet ./...`, and PostgreSQL-backed
  `TEST_POSTGRES_URL=... go test` runs passed (local PostgreSQL 18.7; baseline
  remains 19+). Next: M2 task 2.5.
- **2026-12-16** — M2 task 2.5 complete. Implemented `/t/{id}-{slug}` topic view
  with chronological sanitized posts, author panels (initials avatar fallback,
  username link, default-threshold rank placeholder, post count, joined date),
  pagination with authenticated posts-per-page override clamping, post anchors,
  breadcrumbs, and pinned/locked/edited indicators. Implemented `/p/{id}`
  permalink redirects (non-cacheable 302 because page size is viewer-dependent)
  to the canonical topic page containing the post plus its `#post-{id}` anchor,
  clamped to the visible page range for deleted posts, and topic canonical slug
  redirects preserving query strings. Added dual-dialect read-only author
  summary and visible-posts-before queries, store/service/handler tests for
  visibility, deleted/hidden content, pagination bounds, overrides,
  sanitization, and redirects, plus template helper tests. Debounced view-count
  increments are noted for task 3.5. Verification: `make fmt`, `make generate`,
  `make sqlc`, `make css`, `make test`, `make test-e2e`, `go vet ./...`, and
  PostgreSQL-backed `TEST_POSTGRES_URL=... go test ./...` all passed (local
  PostgreSQL 18.7; baseline remains 19+). Next: M2 task 2.6.
- **2026-12-16** — M2 task 2.6 complete; M2 Read board complete. Added
  `internal/testboard` deterministic seeded board fixture (users/viewers,
  categories, forums, permissions, topics, posts, consistent counters and
  last-post pointers) for tests/dev helpers only, with SQLite/Postgres fixture
  tests; refactored HTTP board test setup to use the fixture and corrected its
  general-forum post count expectation to match the five fixture posts. Added
  seed regression coverage that production seeding creates no board content and
  documented the fixture package in README. Verification: `make fmt`,
  `make generate`, `make sqlc`, `make css`, `make test`, `make test-e2e`,
  `go vet ./...`, and full `TEST_POSTGRES_URL=... go test -count=1 ./...` all
  passed on SQLite, local PostgreSQL 18.7, and PostgreSQL 19.0; M2 exit criteria
  verified. Next: M3 task 3.1.
- **2026-12-17** — M3 task 3.1 complete. Added account form handlers/templates
  and routes for register, login, logout, verify-email (GET confirmation + POST
  consume), resend-verification, forgot/reset password, account settings
  (username update, email change initiate/confirm), change password, and
  session revoke-all. Wired `ManagementService` methods, CSRF-protected forms,
  flash messages, no-store token pages, safe fixed error rendering, rate-limit
  hook interface (`Config.RateLimiter`) with user/IP-scoped keys, best-effort
  account defaults on register/login, and `require_email_verification` write/PM
  gating guard applied to write scaffold routes. Review follow-up added hooks
  for resend-verification, email-change initiation, and password changes
  (documented three new SPEC §13 rate-limit defaults in `internal/seed`),
  associated form errors with inputs via `aria-invalid`/`aria-describedby`,
  activated Settings nav for all settings paths, neutralized cross-user token
  success messages, restricted login `next` to GET paths, and surfaced logout
  revocation errors instead of claiming success. All account handler/flow tests
  now run on both SQLite and PostgreSQL (when `TEST_POSTGRES_URL` is set),
  covering cookies, CSRF rejection on every account POST, token single-use/
  redaction, password-change/reset revocation, email-change confirmation,
  cross-user confirmation wording, open-redirect cases, malformed/oversized
  anti-enumeration inputs, registration toggle, defaults idempotency, and
  rate-limit hook calls. Verification: `make fmt`, `make generate`, `make css`,
  `go test ./... -count=1`, `go vet`, full PostgreSQL suite, and
  `make test-e2e` passed. Next: M3 task 3.2.
- **2026-12-18** — M3 task 3.2 complete. Added public profile
  `/u/{id}-{username}` with bio/location/website/signature, counts, join date,
  rank/initials, canonical slug redirects, and permission-filtered recent
  topics/posts; added profile/signature/preferences and notification settings
  pages with atomic profile+settings updates, theme/timezone/posts-per-page
  application, and settings navigation. Added `signature_html` migration/schema/
  queries and store update/recent-content methods for both dialects; signatures
  are sanitized on save and defensively re-sanitized when rendered under posts
  and on profiles. Added SQLite/PostgreSQL store tests and handler/XSS/CSRF/auth
  tests. Verification: `make fmt`, `make generate`, `make sqlc`, `make css`,
  `make test`, `make test-e2e`, `go vet ./...`, and full
  `TEST_POSTGRES_URL=... go test -count=1 ./...` passed (local PostgreSQL 18.7;
  baseline remains 19+). Next: M3 task 3.3.
- **2026-12-18** — M3 task 3.3 complete. Added new-topic and reply form pages/
  routes with transactional topic+first-post and reply creation, unique slug
  allocation with collision suffixes, atomic post-number allocation, forum/
  topic/author counter and last-post pointer updates, locked/archived checks,
  quote prefill via `?quote=postID` with hidden quote target, and XSS-safe
  Markdown storage/render. Added `/markdown/preview` sanitized fragment endpoint
  (plain HTML, Datastar outer patch, and JSON payload support) with CSRF and
  rate limiting via new documented setting `rate_limit.markdown_preview_per_minute`,
  plus posting flood-control hook. Added dual-dialect store queries/tests,
  concurrent/sequential numbering and counter invariant tests, HTTP gating/XSS/
  flood/preview tests, and a Chromium quote/preview browser test. Verification:
  `make fmt`, `make generate`, `make sqlc`, `make css`, `make test`,
  `make test-e2e`, `go vet ./...`, and full
  `TEST_POSTGRES_URL=... go test -count=1 ./...` passed on local PostgreSQL 18.7.
  Next: M3 task 3.4.

- **2026-12-18** — M3 task 3.4 complete. Added post edit and soft-delete flows:
  `/posts/{id}/edit` GET/POST with edit-window enforcement, moderator override,
  revision snapshots (`post_revisions`), edit count/timestamp and sanitized
  moderator-only revision history; `/posts/{id}/delete` POST with own/moderator
  authorization, first-post topic soft-delete, transactional topic/forum
  counter and last-post pointer recomputation, and profile count adjustments
  preserving `last_active_at`. Added topic-view edit/delete controls, dual-
  dialect locking/recount/adjustment queries, and SQLite/PostgreSQL service and
  HTTP tests including concurrent edits, quote-validation rollback, fixture
  consistency, and XSS/CSRF/verification checks. Review fixes tightened edit
  lock ordering against topic deletion, revalidated viewer auth state in write
  transactions, made forum last-post updates chronologically consistent, sorted
  profile counter updates, avoided quoting race TOCTOU, added moderator audit
  logging and revision-history bounds, and suppressed edit/delete controls on
  deleted topics. Verification: `make fmt`,
  `make sqlc`, `make test`, `make test-e2e`, `go vet ./...`, and full
  `TEST_POSTGRES_URL=... go test -count=1 ./...` passed on local PostgreSQL
  18.7. Next: M3 task 3.5.

- **2026-12-18** — M3 task 3.5 complete. Added `topic_reads`/`forum_reads`
  migrations, schema snapshots, sqlc queries and dual-dialect store methods;
  topic views now record the last visible post and an observed-activity read
  timestamp (so later pages and concurrent replies remain unread) plus
  debounced `view_count` increments (15-minute bounded in-process window per
  topic and viewer, using user IDs or an anonymous `gobb_guest` session cookie),
  with unread indicators on board index, category and forum topic lists. Added
  effective read-mark resolution (later of topic/forum mark), transactional
  mark-forum-read and mark-all-read service methods/routes (`POST
  /forums/{id}/mark-read`, `POST /forums/mark-all-read`) with CSRF,
  unverified-account access, visible forum scoping, and flash/PRG behavior.
  Added SQLite/PostgreSQL store, service and HTTP tests covering monotonic and
  tie-broken marks, unread transitions, per-user isolation, concurrent view
  debounce/failure retry, mark-all rollback, HEAD non-mutation, guest/CSRF
  rejection, hidden forum 404s, multipage/concurrent read bounds, and
  unverified users; documented the mark-all-read route and effective read mark
  in SPEC. Verification: `make fmt`, `make generate`, `make sqlc`, `make css`,
  `make test`, `make test-e2e`, `go vet ./...`, and full PostgreSQL-backed
  `go test -count=1 ./...` passed on local PostgreSQL 18.7. Next: M3 task 3.6.

- **2026-12-18** — M3 task 3.6 complete; M3 Write and identity complete. Verified
  the full M3 exit criteria: a new user can register, verify or resend, log in,
  complete their profile, create topics/replies, quote and preview Markdown,
  edit, delete, and track read state, with verification gating matching the
  spec. Ran `make fmt`, `make generate`, `make sqlc`, `make css`, `go vet ./...`,
  `make test`, `make test-e2e`, uncached SQLite `go test -count=1 ./...` (with
  Chromium browser tests available), and uncached PostgreSQL-backed
  `TEST_POSTGRES_URL=... go test -count=1 ./...` on local PostgreSQL 18.7; all
  passed with no generated diffs. Updated plan position to M4. Next: M4 task 4.1.
- **2026-12-18** — M4 task 4.1 complete. Added the dedicated admin layout with
  sidebar/navigation, dashboard cards, active navigation state, and shell
  placeholders for categories, forums, groups, users, ranks, bans, reports,
  settings, audit log, and maintenance. All `/admin` routes and protected
  fallbacks enforce auth role `admin` (403 for guests/non-admins), admin POSTs
  go through the CSRF middleware, and admin pages are `private, no-store`.
  Added `admin.RequireAdmin` and transaction-ready `admin.RecordAudit` with
  store role revalidation and JSON metadata serialization for upcoming admin
  mutations. Verified with SQLite + PostgreSQL audit/HTTP tests, `make fmt`,
  `make generate`, `make css`, `go vet ./...`, `make test`, `make test-e2e`,
  and full PostgreSQL-backed test runs. Next: M4 task 4.2.
- **2026-12-19** — M4 task 4.2 complete. Added category/forum CRUD with edit
  forms, sibling reorder actions, archive toggling, and two-level subforum
  nesting (cycle/depth guards). Public forum creation seeds the documented
  guests/registered permissions; private forums seed none. Delete guards block
  non-empty categories/forums, including retained soft-deleted/merged topics.
  Added transaction-bound audit entries for every category/forum mutation,
  public subforum ordering/indentation and parent breadcrumbs (new-topic,
  forum, topic, edit-post pages), and dual-dialect store support for updates,
  deletes, locks, and guard counts. Review fixes introduced consistent
  category → topic → forum → post write locking with in-transaction
  authorization/archive/visibility revalidation, category → forum admin locking
  with whole-transaction retries, and concurrent PostgreSQL regression tests. Verified
  with `make fmt`, `make generate`, `make sqlc`, `make css`, `go vet ./...`,
  `make test`, `make test-e2e`, SQLite + PostgreSQL service/handler/store
  tests, and the Chromium admin board CRUD smoke test. Next: M4 task 4.3.
- **2026-12-19** — M4 task 4.3 complete. Added group management pages and
  routes for custom/system group CRUD, membership add/remove, global permission
  editing, and per-forum permission matrix saves with stale forum-set
  protection. Group membership updates synchronize the auth `admin` role and
  Administrators group membership in auth transactions in both directions,
  with transactional audit rollback and stale-admin checks. Added global
  permission resolution to `forum.Authorizer`; posting/reply transactions now
  revalidate viewers so concurrent demotions cannot bypass permissions. Seed
  defaults only apply global permissions when creating a system group so admin
  revocations survive restarts. Added migration `00006`, store queries, and
  SQLite/PostgreSQL tests covering resolution after changes, transaction
  rollback, concurrent membership removals, concurrent forum creation/reorder
  with matrix saves, stale matrix rejection, and malformed form submissions.
  Verified with `make fmt`, `make generate`, `make sqlc`, `make css`,
  `go vet ./...`, `make test`, `make test-e2e`, and full PostgreSQL-backed
  test runs. Next: M4 task 4.4.
- **2026-12-19** — M4 task 4.4 complete. Added user administration,
  rank management/display, and user/email/IP bans: migration `00008` with
  ranks, bans, and the admin ban gate lock table; dual-dialect queries and
  store methods for admin user listing/locking, ranks, bans, active-ban checks,
  and gate locking; `admin.UserService`, `RankService`, and `BanService`;
  `/admin/users`, `/admin/ranks`, and `/admin/bans` pages/routes with audited
  transactional mutations; auth-transaction session revocation and role/group
  synchronization; one-time default rank seeding with admin edits/deletions
  preserved and DB-backed rank titles in topics/profiles; trusted-proxy client
  IP resolution (including repeated `X-Forwarded-For` headers) wired into auth
  middleware, login/write checks, and ban enforcement; login/ban-gate race
  protection; refreshed auth-state email + client IP ban checks inside forum
  write transactions; and deterministic account locking for concurrent admin
  renames. Added SQLite/PostgreSQL store, service, HTTP, forum, seed, and
  client-IP tests covering admin user actions, role/group sync, ban
  enforcement/expiry/unban/session revocation, trusted proxies, concurrent
  rename/ban regressions, and rank CRUD/display. Verified with `make fmt`,
  `make generate`, `make sqlc`, `make css`, `go vet ./...`, `git diff --check`,
  `make test`, `make test-e2e`, race-targeted tests, and
  `TEST_POSTGRES_URL=... go test ./... -count=1` on local PostgreSQL 18.7.
  Next: M4 task 4.5.

- **2026-12-19** — M4 task 4.5 complete. Implemented moderator actions across
  `internal/forum/moderation.go`, dual-dialect sqlc/store queries, and
  `internal/http/moderation.go`: pin/unpin, lock/unlock, move, topic/post
  soft-delete and restore, split (selected replies into a renumbered new topic
  with author preservation and source gaps), and merge (contiguous renumbering,
  source redirect, counters/pointers). Added moderator placeholders and forms
  to topic/forum views, deleted-topic/post restore controls, merged-topic
  redirects, and editable/restorable moderator topic-page controls with CSRF
  enforcement. Added SQLite/PostgreSQL transaction tests for move/split/merge
  counters and post_number rules, permissions, audit rollback, and
  HTTP/handler plus Chromium browser moderation tests. Search index updates
  are deferred to task 5.3 where the search tables/service are introduced (the
  moderation mutations keep topic/forum/deleted state ready for transactional
  indexing). Verified with `make fmt`, `make generate`, `make sqlc`,
  `make css`, `go vet ./...`, `git diff --check`, `make test`,
  `make test-e2e`, and full `TEST_POSTGRES_URL=... go test -count=1 ./...`
  (local PostgreSQL 18.7). Next: M4 task 4.6.

- **2026-12-20** — M4 task 4.7 complete. Added validated/persisted site
  settings administration (`/admin/settings`) across all §13 defaults with
  per-field errors, audit logging, admin-role revalidation, invalid-stored-
  settings recovery, and serialized updates via migration `00010` +
  `LockSettingsGate`. Added `markdown.allow_images`, `enable_tables`,
  `enable_task_lists`, `enable_strikethrough`, and `linkify` defaults/options;
  wired them through canonical stored HTML + render-time display/preview/plain-
  text filtering in forum, profile, report, edit-revision, and theme handlers.
  Added SQLite/PostgreSQL store/service/HTTP concurrency, audit-rollback,
  recovery, settings-effect, and maintenance placeholder tests. Review fixes
  addressed concurrent settings updates, invalid stored-settings recovery,
  consistent Markdown toggles for existing content, rollback coverage, and
  limiter labeling. Verified with `make fmt`, `make generate`, `make sqlc`,
  `go vet ./...`, `git diff --check`, `make test`, `make test-e2e`, and full
  `TEST_POSTGRES_URL=... go test -count=1 ./...` on local PostgreSQL 18.7.
  Next: M4 task 4.8.

- **2026-12-19** — M4 task 4.6 complete. Added migration `00009` (`reports` with
  post-only target/FK and open→resolved/dismissed integrity checks),
  dual-dialect permission-scoped report/audit queries/stores with consistent
  read snapshots and database admin-role checks, and store/service/HTTP tests.
  Added verified/rate-limit-hooked `POST /posts/{id}/report` with a topic-page
  report form, `/mod/reports` status-filtered paginated moderator queue with
  resolve/dismiss and moderator navigation link, `/admin/reports` admin queue,
  and `/admin/audit` filtered/paginated audit log showing actor, target, forum,
  and escaped metadata. Review fixes covered stale-admin/demotion races,
  authorization-before-status disclosure, literal audit substring filters,
  transaction-bound pagination, report resolver FK consistency, and oversized
  audit page validation. Verified with `make fmt`, `make generate`, `make sqlc`,
  `make css`, `go vet ./...`, `git diff --check`, `make test`, `make test-e2e`,
  and full `TEST_POSTGRES_URL=... go test -count=1 ./...` (local PostgreSQL
  18.7). Next: M4 task 4.7.

- **2026-12-21** — M4 task 4.8 complete; M4 Moderation and administration
  complete. Added report-resolution dialogs to the mod/admin report queues with
  local dialog semantics, Datastar form submission, SSE `#report-queue` patches
  with inline notices/stale-conflict refresh, and `noscript` plain HTML form
  fallback; non-Datastar POST behavior remains PRG redirects. Added HTTP tests
  (SQLite + PostgreSQL) for dialog markup, patch responses, conflict refresh,
  and resolve/dismiss persistence plus a Chromium browser test covering dialog
  open/ARIA/focus/cancel and Datastar resolve/dismiss without navigation or CSP
  violations. Verified M4 exit criteria and full gates: `make fmt`,
  `make generate`, `make sqlc`, `make css` (no generated diff), `go vet ./...`,
  `git diff --check`, `make test`, `make test-e2e`, and full
  `TEST_POSTGRES_URL=... go test -count=1 ./...` on local PostgreSQL 18.7.
  Updated plan position to M5. Next: M5 task 5.1.

- **2026-12-21** — M5 task 5.1 complete. Added topic/forum subscriptions,
  bookmarks, `@username` mention linking/detection in stored Markdown and
  previews, preference-driven reply/quote/mention/new-topic notification
  selection with per-post dedup, moderation notifications, transactional PM
  notification helper, notification list/unread badge/mark-read/mark-all-read,
  permission/deleted-content filtering, saved lists, and Datastar topic/forum
  toggle and badge patches with non-JS fallbacks. Updated SPEC routes/feature
  list. Verified with `make fmt`, `make generate`, `make sqlc`, `make css`,
  `go vet ./...`, `git diff --check`, `make test`, `make test-e2e`, and
  PostgreSQL-backed tests (local PostgreSQL 18.7). Next: M5 task 5.2.

- **2026-12-21** — M5 task 5.2 complete. Added private-message conversations,
  participants, messages, inbox/sent views, compose/reply, unread tracking,
  mark-read on view, sender soft-delete window, `use_pm`/verification gating,
  participant-isolated reads and notifications, and sanitized Markdown
  rendering. Added store/forum/HTTP tests for participant isolation, unread
  counts, edit-window expiry, rate-limit hook, permissions, and XSS. Verified
  with `make fmt`, `make generate`, `make sqlc`, `make css`, `go vet ./...`,
  `git diff --check`, `make test`, `make test-e2e`, and PostgreSQL-backed tests.
  Next: M5 task 5.3.
- **2026-12-21** — M5 task 5.3 complete. Added PostgreSQL `tsvector`/GIN and
  SQLite FTS5 search indexes, transactional index updates across post and
  moderation flows, rebuild action, `/search` page with permission filtering,
  forum/author filters, relevance/recent sort, pagination, rate limiting,
  sanitized highlighted excerpts, query bounds, and admin maintenance rebuild
  with audit. Added unit/store/forum/admin/HTTP tests on SQLite and PostgreSQL.
  Verified with `make fmt`, `make generate`, `make sqlc`, `make css`,
  `go vet ./...`, `git diff --check`, `make test`, `make test-e2e`, and full
  PostgreSQL-backed tests. Next: M5 task 5.4.

- **2026-12-22** — M5 task 5.4 complete. Added `attachments` migration/schema
  and dual-dialect queries/stores, local media storage under `DATA_DIR` with
  atomic random-key writes and temp cleanup, content-sniffed attachment/avatar
  validation with re-encoding and checksums, transactional attachment binding on
  topic/reply/edit, permission-checked downloads with safe headers, inline
  image/attachment-card rendering, avatar upload/processing/serving with
  generated initials fallback, verification/attach-permission/upload-rate-limit
  enforcement, and 24h orphan upload cleanup. Added storage/store/forum/HTTP
  security and access-control tests (SQLite + PostgreSQL) plus a Chromium
  browser upload test. Verified with `make fmt`, `make generate`, `make sqlc`,
  `make css`, `go vet ./...`, `git diff --check`, `make test`, `make test-e2e`,
  and full PostgreSQL-backed tests. Next: M5 task 5.5.

- **2026-12-22** — M5 task 5.5 complete. Added admin maintenance actions to
  recount forum/topic/user counters and last-post pointers, rebuild the search
  index, and clean pending orphan uploads older than 24h with transactional
  audit records. Added dual-dialect store queries/helpers and maintenance
  forms/routes on `/admin/maintenance`, with storage wired into the admin
  service. Added SQLite/PostgreSQL store, service, and HTTP tests that
  deliberately corrupt counters/pointers then rebuild, cover orphan upload
  cleanup and authorization/CSRF, and verify counters stay consistent after
  moderation flows. Verified with `make fmt`, `make generate`, `make sqlc`,
  `make css`, `go vet ./...`, `git diff --check`, `make test`, `make test-e2e`,
  and full PostgreSQL-backed tests. Next: M5 task 5.6.

- **2026-12-22** — M5 task 5.6 complete; M5 Community features complete.
  Verified all M5 exit criteria and full gates: `make fmt`, `make generate`,
  `make sqlc`, `make css`, `go vet ./...`, `git diff --check`, `make test`,
  `make test-e2e`, full uncached `TEST_POSTGRES_URL=... go test -count=1 ./...`
  against SQLite and local PostgreSQL 18.7, and all 20 Chromium browser tests
  (including community toggles/badge and upload forms). Updated plan position
  to M6. Next: M6 task 6.1.

- **2026-12-22** — M6 task 6.1 complete. Added `internal/ratelimit` fixed-window
  per-key limiter (constant memory per active key, periodic expired-key pruning,
  zero-value safe), installed it as the `internal/http` default when no limiter
  is injected and passed an explicit instance from `cmd/server`. Documented it
  in SPEC architecture. Added fake-clock limiter unit tests, trusted/untrusted
  proxy rate-limit subject HTTP tests, default-installer test, and a production
  `cmd/server` test covering forwarded-IP buckets and 429/Retry-After. Verified
  with `make test`, `make test-e2e`, `go vet ./...`, `git diff --check`, and the
  full PostgreSQL-backed suite. Next: M6 task 6.2.

- **2026-12-22** — M6 task 6.2 complete. Completed the security review/hardening
  pass with no remaining high-risk findings. Bounded multipart CSRF parsing so
  anonymous/banned/unverified requests use the small form cap while only
  authenticated write-capable viewers receive the upload budget; blocked active
  email/IP bans during registration; added HTTPS HSTS, private/no-store cache
  headers for authenticated HTML, `__Host-` guest view cookies on HTTPS,
  stricter Markdown URL validation, and canonical redirect query control-char
  sanitization. Added security regression tests. Verified with `make test`,
  `make test-e2e`, `go vet ./...`, `git diff --check`, and PostgreSQL-backed
  tests. Next: M6 task 6.3.

- **2026-12-22** — M6 task 6.3 complete. Added persistent theme selection
  (guest `gobb_theme`/`__Host-gobb_theme` cookie, authenticated user-setting
  sync, header cycle toggle), fixed global box sizing for mobile overflow,
  added fixed mobile bottom navigation with unread badges and a mobile menu,
  responsive topic cards, loading/busy states for Datastar preview/toggle/
  notification/report actions, reduced-motion CSS overrides, dialog
  `aria-modal`, and `role="alert"` field errors. Added HTTP and Chromium
  regression tests covering theme persistence, responsive navigation/cards,
  horizontal overflow, reduced motion, accessible control names, and dialog
  Tab/Escape/focus-return behavior. Verified with `make fmt`, `make generate`,
  `make css`, `go vet ./...`, `git diff --check`, `make test`, `make test-e2e`,
  and uncached full PostgreSQL-backed tests. Next: M6 task 6.4.

- **2026-12-22** — M6 task 6.4 complete. Extended the production binary e2e
  smoke with a full SQLite community workflow (create-admin, admin settings and
  board setup, register/verify email via development mail link, logout/login,
  topic with attachment upload and guest download, reply/edit, moderation pin,
  search, and member account/profile settings). Added GitHub Actions CI with
  SQLite/Chromium/e2e and PostgreSQL 19 jobs and documented the matrix in the
  README. Verified with `make fmt`, `go vet ./...`, `git diff --check`,
  `make test`, `make test-e2e`, and the uncached full PostgreSQL-backed suite
  against PostgreSQL 19.0. Next: M6 task 6.5.

- **2026-12-22** — M6 task 6.5 complete. Updated README with the final feature
  overview, detailed configuration (data dir/secret, SMTP, uploads/avatars,
  trusted proxies, site settings), create-admin behavior, PostgreSQL 19+
  requirements, reverse-proxy deployment, SQLite/PostgreSQL backup and restore
  procedures, forward-only upgrade/migration notes, maintenance actions, and
  security notes. Reconciled `docs/SPEC.md` and `docs/PLAN.md` with final
  implementation behavior. Verified docs against config, CLI, auth, HTTP,
  forum/admin, storage, client IP, rate limiter, schema/migrations, Makefile,
  and CI sources; ran `go vet ./...`, `make test`, `make test-e2e`, and
  `git diff --check`. Next: M6 task 6.6.

- **2026-12-22** — M6 task 6.6 complete; M6 and all milestones complete.
  Ran release gates: `make fmt`, `make generate`, `make sqlc`, `make css`
  (Tailwind v4.3.5 locally; no CSS diff), `go vet ./...`, `git diff --check`,
  `make test`, uncached `CHROME=/usr/bin/chromium go test -count=1 ./...`,
  `make test-e2e`, and an uncached full suite against a disposable `postgres:19`
  container (PostgreSQL 19.0) with `TEST_POSTGRES_URL` and Chromium. All
  packages, Chromium browser tests, and production-binary workflow/smoke tests
  passed on SQLite and PostgreSQL. Release-readiness notes: CI matrix
  (`.github/workflows/ci.yml`) matches the verified local matrix; security,
  rate-limit, and accessibility tasks 6.1–6.3 are complete with no known
  high-risk findings; docs match binary behavior. Documented limitations:
  reserved `/members` placeholder, development email link logging when SMTP is
  unconfigured, in-process rate limits, and no separate migrate CLI. v1.0 is
  release-ready.
