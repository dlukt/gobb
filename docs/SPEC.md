# gobb — Classic Forum Software Specification

**Status:** Implemented (v1.0)
**Last updated:** 2026-12-22
**Stack:** Go, templ, Datastar, shadcn-templ, sqlc, pgx/v5, modernc SQLite, goose, `github.com/deicod/auth`

## 1. Vision and Scope

gobb is a self-hosted, single-tenant community forum in the spirit of phpBB3 and
vBulletin: categories, forums, topics, posts, groups, moderation, private
messages, search, and an admin panel. It keeps the familiar forum mental model
and interaction density while using a modern implementation: server-rendered
HTML, progressive Datastar enhancements, Markdown, responsive light/dark UI,
strong defaults, and a single embedded binary.

### Goals

- Classic forum feature set with clear, familiar navigation and moderation flows.
- Server-rendered HTML first; JavaScript only enhances specific interactions.
- Zero-config SQLite deployment and first-class PostgreSQL support from day one.
- Secure authentication and authorization with explicit permission checks.
- Clean, testable architecture with shared behavior across both databases.

### Non-Goals (v1)

- Real-time chat, activity streams, or social-network style feeds.
- A separate SPA or public JSON/REST API.
- Multi-tenant hosting (one community per installation).
- Federation (ActivityPub), plugins/themes marketplace, or mobile apps.
- BBCode authoring (kept as a future parser extension).
- Full-text search across private messages.
- S3/object-storage backends (storage is behind an interface; local disk in v1).

### Terminology

- **Category:** top-level grouping of forums on the board index.
- **Forum:** a container of topics; may contain subforums.
- **Topic:** a thread with a first post and replies.
- **Post:** a message inside a topic. The first post is post number 1.
- **Viewer:** the authenticated user, or an anonymous guest.
- **Moderator:** a user with `moderate` permission on a forum.
- **Administrator:** a user with `auth` role `admin`; bypasses forum permissions.

## 2. Roles and Personas

- **Guest:** anonymous visitor; can browse forums granted to the Guests group.
- **Registered user:** authenticated account; can post/reply where permitted.
- **Moderator:** registered user granted forum moderation permissions.
- **Administrator:** manages board structure, users, groups, permissions, and
  settings; can moderate everywhere.

## 3. Features (v1)

### 3.1 Board Browsing

- Board index listing visible categories/forums with topic/post counts, last
  post links, and unread indicators for authenticated users. Includes search
  for viewers with search permission and totals for the forums they can see.
- Category and forum pages with breadcrumbs.
- Forum topic list: pinned topics first, then most recent activity; columns for
  title, author, reply count, view count, and last post.
- Pagination with configurable default page sizes (topics per page, posts per
  page); authenticated users can override posts per page.
- Topic view: posts in chronological order with author panel (avatar, username,
  rank, post count, joined date), post actions, permalinks, and pagination.
- Guests see only forums with `view` permission granted to the Guests group.
- Unread state for authenticated users:
  - A topic is unread when `topics.last_post_at` is newer than the user's last
    read mark. The effective mark is the later of the topic's `topic_reads`
    mark and any `forum_reads` mark for its forum.
  - Viewing a topic records the last read post/time.
  - "Mark forum read" and "mark all read" actions update `forum_reads`.

### 3.2 Topics and Posts

- Create topic (title + first post) where viewer has `post_topic`.
- Reply where viewer has `reply`; topic must not be locked or deleted.
- Optional quote of an existing post, rendered as a Markdown blockquote with
  attribution.
- Edit own post; moderators can edit any post. Each edit snapshots the previous
  body as a revision and increments the edit count. Edit history is visible to
  moderators; "edited" metadata is public.
- Soft-delete and restore posts/topics. Deleted content is hidden from regular
  users and excluded from counters/search; moderators see deleted placeholders
  and can restore.
- Members can delete their own replies and confirm topic deletion from their
  first post while every visible post in the topic is theirs. Only a moderator
  can delete a topic with visible replies from other members. The confirmation
  explains that deletion hides the entire discussion, including replies, until
  a moderator restores it.
- Pinned and locked states with clear indicators; locked topics reject replies.
- Markdown (GitHub-flavored) authored server-side, rendered to sanitized HTML.
- Topic titles are single-line and bounded to 200 characters; post Markdown bodies
  are bounded to 50,000 characters.
- Post permalinks (`/p/{postID}`) redirect to the canonical topic page and
  anchor.
- View counts increment per topic view (debounced per session/user) and post
  counts are maintained for authors.
- Topic titles, forum descriptions, signatures, and profiles are treated as
  user content and escaped or sanitized appropriately.

### 3.3 Moderation

Forum moderators (and admins) can:

- Pin/unpin and lock/unlock topics.
- Move a topic to another forum.
- Soft-delete/restore topics and posts.
- Split selected posts into a new topic (choose title and destination forum; the
  first selected post becomes the new topic's first post, authored preserved).
- Merge one topic into another (posts appended and renumbered; source topic kept
  as a redirect to the target).
- Review and resolve/dismiss reported content.

Forum moderation endpoints enforce forum permissions server-side. The audit log
records the actor, action, target, metadata, and timestamp.

Only board administrators (auth role `admin`) can create or revoke site-wide
account, email, and IP bans. To request a ban or revocation, moderators should
contact a board administrator privately with the report number, a link to the
reported post, and the reason for the request. Use a private message where
available or the board's staff contact method. Administrators review the report
and manage bans under **Administration → Bans**.

### 3.4 Authentication and Accounts

- Powered by `github.com/deicod/auth` v1.4.1 using its `Service` /
  `ManagementService` APIs directly (not its JSON `/auth/*` handlers). The
  adapter holds the `auth.ManagementService` returned by the factory so the
  additional account/management operations are available.
- Supported flows:
  - Register with email, username, password.
  - Login and logout. Login is by email and password (as defined by the auth
    package).
  - Email verification via token link, plus resending the verification email
    via `ResendVerificationEmail` (anti-enumeration behavior matching
    forgot-password: oversized addresses rejected, all other requests report
    success without revealing account state).
  - Forgot password / reset password via token link; password reset revokes all
    sessions.
  - Authenticated change password via `ChangePassword` (current password +
    new password); revokes all sessions, so the user signs in again.
  - Email change with confirmation token and alert to the old address.
  - Admin management: verify a password, change username, change role, revoke
    all sessions.
- Sessions are opaque tokens from the auth package, stored in an `HttpOnly`,
  `SameSite=Lax`, `Secure` (when `BASE_URL` is HTTPS) cookie. The database stores
  only the token hash.
- Registration sends a verification email. `verification.require_email` defaults
  to `true`:
  - Unverified users can browse, manage account settings/profile fields,
    bookmarks/subscriptions, and resend verification.
  - Unverified users cannot create topics, reply, edit posts, report content,
    use private messages, or upload attachments/avatars until verified.
  - Disabling the setting removes the write restrictions.
- Passwords are hashed with Argon2id via the auth package. Email delivery uses a
  custom `email.Sender` implementation rendering templ templates; when SMTP is
  not configured, a development mailer logs verification/reset links instead.
- CSRF protection is enforced on all state-changing requests.

**Auth package integration notes (deicod/auth v1.4.1):**

- `auth.Service` remains unchanged for compatibility. The `auth.ManagementService`
  interface adds `ResendVerificationEmail`,
  `ChangePassword`, `VerifyPassword`, `RevokeSessionsByUser`, `UpdateUsername`,
  `UpdateRole`, and `Close`. The same operations are available on the
  transaction-bound API (`InTx`/`WithTx`) where applicable.
- Its HTTP handlers are JSON + Bearer-token oriented and are not mounted; gobb's
  HTML form handlers call the service methods directly and manage cookie
  sessions/CSRF itself.
- `ChangePassword` requires the user ID from the authenticated session (never
  from request data) and revokes every session for the user; gobb clears the
  session cookie and redirects to login after a successful change.

### 3.5 Profiles, Avatars, Ranks, Signatures

- Public profile page: username, avatar, rank, join date, post/topic counts,
  bio, location, website, signature, recent topics/posts (respecting forum
  permissions).
- Users can edit profile fields, signature (Markdown, sanitized), and
  preferences (timezone, theme, posts per page, notification toggles).
- Avatar upload: validated image, decoded/re-encoded/bounded to a sensible size;
  default generated initials avatar when absent. Served through an application
  handler.
- Ranks are configured by administrators (title + minimum post count); a user's
  rank is the highest rank whose threshold is met.

### 3.6 Private Messages

- Conversation/message model (not legacy per-message subject chains):
  - Each conversation has a subject and participants.
  - Messages are authored by a participant, body stored as Markdown.
  - Inbox/sent view, unread count, mark-read on view.
  - New PM creates an in-app notification.
- Sender may soft-delete their own message within the allowed edit window.
- Requires global permission `use_pm`.
- No PM attachments, PM search, or PM reporting in v1.

### 3.7 Subscriptions, Bookmarks, Notifications, Read State

- Topic subscriptions (auto-subscribe on posting/replying optional per user
  preference) and forum subscriptions.
- Bookmarks for topics.
- In-app notifications with unread badge for:
  - New reply in a subscribed topic.
  - New topic in a subscribed forum.
  - Quote/reply to one of the user's posts.
  - `@username` mention.
  - New private message.
  - Moderation actions affecting the user's content where appropriate.
- Notification list with mark-read and mark-all-read. The list and unread
  badge show notifications for currently accessible content. Mark-all-read
  clears stale notifications for unavailable targets and retains notifications
  hidden by forum or site-wide permissions.
- Email notifications/digests are out of scope for v1 (only auth emails are
  sent).

### 3.8 Search

- Search topic titles and post bodies with optional forum and author filters;
  sort by relevance or recency.
- Results are permission-filtered: only visible, non-deleted posts from visible
  forums; forum filter validates access.
- Markdown is converted to plain text before indexing.
- Spaces or `AND` join terms that must all match. Unquoted `OR` separates
  groups, so `otters kelp OR seals` matches posts with both `otters` and `kelp`
  or posts with `seals`.
- Double quotes enclose a phrase. Prefix a term or phrase with `-` to exclude it
  from every group. `penguins OR seals -puffins` matches posts with `penguins`
  or `seals` that contain no `puffins`. A query needs a searchable positive term
  or phrase.
- PostgreSQL uses a weighted title/body `tsvector` with a GIN index and the
  English text search dictionary. SQLite uses an FTS5 virtual table with the
  `unicode61` tokenizer and BM25 ranking. Both apply the same Boolean rules.
  Their text analysis and relevance ranking can differ.
- Search index updates happen in the same transaction as post create/edit/
  delete. A maintenance command can rebuild indexes.
- Rate-limited and bounded query syntax; no PM indexing.

### 3.9 Attachments and Media

- Attach files to posts where viewer has `attach` permission.
- Default limits (configurable in site settings): max 10 MiB per file, max 5
  attachments per post; allowlist of images (JPEG/PNG/GIF/WebP), PDF, plain text,
  and ZIP.
- Validate by content sniffing and whitelist; store under `DATA_DIR` with random
  keys outside any public static root.
- Attachment downloads are permission-checked against the owning forum (private
  forum attachments are not publicly addressable).
- Images may render inline in posts; other types show a download card.
- Re-encode/validate images where possible; never execute uploaded content; serve
  with `X-Content-Type-Options: nosniff` and safe `Content-Disposition`.
- Uploads are atomic: file write + DB record; orphan temp files are cleaned up
  periodically or at startup.

### 3.10 Administration

Admin panel (`/admin`, requires auth role `admin`):

- Categories and forums: create, edit, reorder, nest subforums (two levels),
  and delete empty categories/forums. Forums also have an archive flag that
  keeps content readable while rejecting new topics and replies.
- Groups and permissions: system/custom groups, membership, global permissions,
  per-forum permission matrix.
- Users: search/list, profile view, role updates (admin), username updates,
  session revocation, ban/unban, group assignments.
- Ranks: CRUD.
- Reports queue and audit/moderation log.
- Site settings: site name/tagline, registration toggle, email verification
  requirement, page sizes, upload limits, edit window, flood control intervals,
  Markdown/image options.
- Maintenance actions: recount forum/topic/user counters and last-post
  pointers, rebuild search index, clean pending orphan uploads older than 24
  hours; all actions are audited.
- The public member directory (`GET /members`) and `view_members` enforcement
  are reserved for a future release; `/members` currently serves an HTTP 501
  placeholder.

### 3.11 Seeding and Admin CLI

- Startup applies idempotent seeds for system groups (Guests,
  Registered, Moderators, Administrators), global permissions, default site
  settings, default ranks (seeded once so administrator edits and deletions
  survive restarts), and forum permission defaults. Default global permissions
  are applied only when a system group is first created, so administrator
  changes (including revoked permissions) survive restarts.
- A fresh installation starts with a public Community category, a General
  Discussion forum, and a pinned welcome topic by the credentialless
  `Board.Team` author. The starter board is created once. Upgrades and restarts
  preserve the board’s existing structure, including an empty board.
- The first administrator is created from the command line:
  - `server create-admin` runs interactively by default, prompting for
    username, email, and password (hidden input), validating with the same
    rules as registration.
  - Flags/environment input support automation and Docker/headless workflows.
  - It uses the auth service to create a verified account, promotes it to
    `admin`, ensures Administrators group membership, and records an audit
    entry. Duplicate email/username fails with a clear error.
- The administrator can manage categories, forums, and site settings through
  `/admin` after signing in.

## 4. Information Architecture and Routes

Canonical URLs include numeric IDs for stability plus a cosmetic slug. Requests
with a missing or outdated slug 301-redirect to the canonical path. Pagination
uses `?page=N` (1-based). State changes use POST and then redirect (PRG) for
plain HTML; Datastar requests receive patched fragments.

### Public routes

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/` | Board index |
| GET | `/c/{id}-{slug}` | Category page |
| GET | `/f/{id}-{slug}` | Forum topic list (`?page=`) |
| GET | `/t/{id}-{slug}` | Topic view (`?page=`, `?quote=postID`) |
| GET | `/p/{id}` | Post permalink (redirects to topic anchor) |
| GET | `/new-topic?forum={id}` | New topic form |
| POST | `/f/{id}/topics` | Create topic |
| POST | `/t/{id}/replies` | Create reply |
| GET | `/posts/{id}/edit` | Edit post form |
| POST | `/posts/{id}/edit` | Submit post edit |
| POST | `/posts/{id}/delete` | Soft-delete own post |
| POST | `/posts/{id}/report` | Report post |
| POST | `/markdown/preview` | Sanitized Markdown preview fragment |
| POST | `/topics/{id}/bookmark` | Toggle bookmark |
| POST | `/topics/{id}/subscribe` | Toggle subscription |
| POST | `/forums/{id}/subscribe` | Toggle forum subscription |
| POST | `/forums/{id}/mark-read` | Mark forum read |
| POST | `/forums/mark-all-read` | Mark all visible forums read |
| GET | `/search` | Search form/results |
| GET | `/members` | Reserved placeholder (HTTP 501); member directory deferred |
| GET | `/u/{id}-{username}` | Public profile |
| GET | `/attachments/{id}` | Permission-checked attachment |
| GET | `/avatars/{userID}` | Avatar image |
| GET | `/assets/...`, `/healthz` | Existing static assets and health check |

### Account/auth routes

| Method | Path | Purpose |
| --- | --- | --- |
| GET/POST | `/register` | Registration form/submit |
| GET/POST | `/login` | Login form/submit |
| POST | `/logout` | Logout and clear cookie |
| GET | `/verify-email?token=...` | Confirmation page (token in hidden form) |
| POST | `/verify-email` | Consume verification token |
| GET/POST | `/resend-verification` | Request a fresh verification email |
| GET/POST | `/forgot-password` | Request reset email |
| GET | `/reset-password?token=...` | Reset form |
| POST | `/reset-password` | Consume reset token + new password |
| GET/POST | `/settings/profile` | Profile/signature/preferences |
| GET/POST | `/settings/account` | Username/email changes |
| GET/POST | `/settings/password` | Change password (current + new; signs out all sessions) |
| GET/POST | `/settings/notifications` | Notification preferences |
| POST | `/theme` | Persist light/dark/system theme cookie and member setting |
| POST | `/settings/sessions/revoke-all` | Revoke all sessions |
| GET | `/notifications` | Notification list |
| POST | `/notifications/{id}/read`, `/notifications/read-all` | Mark read |
| GET | `/bookmarks`, `/subscriptions` | Saved/subscribed lists |
| GET | `/messages`, `/messages/{id}` | PM inbox/conversation |
| GET/POST | `/messages/new`, `/messages/{id}/replies` | Compose/reply |
| POST | `/messages/{id}/messages/{messageID}/delete` | Soft-delete own PM message in window |

### Moderation and admin routes

- `/mod/reports` (with `?status=open|resolved|dismissed|all`) and
  `POST /mod/reports/{id}/resolve` (`action=resolve|dismiss`) for report
  handling; `/admin/reports` mirrors the queue for administrators with
  `/admin/reports/{id}/resolve`.
- `GET /mod/topics/{id}/split` opens the paginated reply picker. Page controls
  carry the selected replies, and submitting the split moves them together.
- `GET /mod/topics/{id}/merge` searches eligible destinations by title. The
  preview shows both topics before the moderator confirms the merge.
- `POST /mod/topics/{id}/{pin|lock|move|delete|restore|split|merge}`.
- `POST /mod/posts/{id}/{delete|restore}`.
- `/admin/categories`, `/admin/forums`, `/admin/groups`, `/admin/users`,
  `/admin/ranks`, `/admin/bans`, `/admin/reports`, `/admin/settings`,
  `/admin/audit`, `/admin/maintenance` with create/update/delete POST actions.
  Category and forum management also exposes edit forms and sibling reorder
  POST actions; public boards order subforums under their parent forum and
  include parent forum breadcrumbs. Group management exposes edit, membership,
  global permission, and per-forum permission matrix POST actions; membership
  changes in the Administrators group synchronize the auth `admin` role via
  auth transactions. User management exposes search/detail pages plus
  username, role, session-revocation, group-assignment, and ban POST actions.
  Rank management exposes CRUD forms. Ban management exposes administrator-only
  create and revoke actions with user, email, or IP identifiers and optional expiry.
- Admin panel access requires auth role `admin`; all admin actions are
  permission-checked server-side and audited.

## 5. Interaction and UI Model

### Server-rendered first

- templ layouts/pages render complete HTML; normal forms work without
  JavaScript.
- Datastar enhances targeted interactions:
  - Markdown live preview via debounced `/markdown/preview` plus a manual
    Preview button.
  - Quote links prefilling the reply form with attributed Markdown.
  - Bookmark/subscription toggles and notification mark-read/mark-all actions
    updating fragments over SSE with busy/disabled states; notification actions
    also patch the unread badges.
  - Report resolve/dismiss confirmation dialogs with accessible modal focus
    handling.
  - Theme preference persistence across guest cookie and member settings.
- State-changing endpoints detect Datastar requests and respond with SSE patches
  via `internal/datastar`; non-Datastar requests get standard redirects/HTML.
- Datastar extensions are loaded only on pages that need them; the document
  nonce and strict CSP remain intact.

### Design system

- Reuse `components` (shadcn-templ) and semantic tokens in
  `assets/css/tokens.css`; light/dark themes follow user preference via cookie/
  session with system default.
- Responsive layouts: board/topic lists adapt to cards on small screens; sticky
  mobile nav with unread/notification badges.
- Accessible: semantic HTML, visible focus, keyboard-navigable dialogs/menus,
  proper labels/errors, skip link, reduced-motion support.

### Markdown

- Goldmark with GFM extensions; raw HTML disabled; renderer output passed through
  a strict allowlist sanitizer (e.g. bluemonday).
- Allowed constructs: headings, paragraphs, emphasis, lists, blockquotes, code
  blocks, tables, links (safe schemes), images (safe schemes/https), task lists.
- Mention linking happens after sanitization via a controlled renderer pass;
  mention tokens are escaped/validated against usernames.
- Store both `body_md` and sanitized `body_html`; preview returns the same
  pipeline output.
- External links get `rel="nofollow ugc noopener"` and target behavior as
  appropriate.
- Parser is an interface so BBCode can be added later.

## 6. Architecture

```
cmd/server/                 process entrypoint, create-admin CLI, config wiring, graceful shutdown
internal/config/            env parsing and validation, DATA_DIR/secret preparation
internal/database/          SQLite/PostgreSQL connections and embedded forum migrations
internal/http/              routes, middleware, HTML handlers, Datastar adapters, security headers
internal/views/             templ layouts, pages, partials, email templates
internal/auth/              adapter around deicod/auth: cookies, CSRF, mailer, middleware, service wiring
internal/admin/             admin services: bootstrap, board, groups, users, ranks, bans, settings, audit, maintenance
internal/forum/             domain services: boards, topics, posts, moderation, acl, community, pm, media
internal/store/             domain interfaces, shared models, transaction contract
internal/store/postgres/    store implementation over generated pgx sqlc queries
internal/store/sqlite/      store implementation over generated sqlc SQLite queries
internal/storage/           local media/avatar storage behind interfaces
internal/ratelimit/         in-process per-key fixed-window rate limiter
internal/clientip/          client IP resolution honoring trusted proxies
internal/markdown/          Markdown render/sanitize + mention pass
internal/search/            search service and dialect-specific index adapters
internal/seed/              system defaults and the one-time starter board
internal/datastar/          Datastar request parsing and HTML/SSE response helpers
internal/db/postgres/       sqlc-generated pgx/v5 code (do not hand-edit)
internal/db/sqlite/         sqlc-generated database/sql code (do not hand-edit)
db/migrations/postgres/     goose SQL migrations
db/migrations/sqlite/       goose SQL migrations
db/schema/postgres.sql      schema snapshot consumed by sqlc
db/schema/sqlite.sql        schema snapshot consumed by sqlc
db/queries/postgres/        sqlc query sources
db/queries/sqlite/          sqlc query sources
tests/e2e/                  production binary smoke and workflow tests
data/                       runtime data: SQLite DB, uploads, avatars, secret (gitignored)
```

### Domain boundaries

- HTTP handlers parse/validate requests, enforce authentication/CSRF, call
  domain services, and render views/patches. They do not contain SQL.
- Domain services own transaction policy, permission checks, counters, and
  side effects (search index, notifications, audit log).
- Store interfaces expose domain-level methods; sqlc-generated code stays inside
  dialect store packages.
- Markdown, storage, search, and mail are interfaces for testability.

## 7. Database Layer

### 7.1 Decisions

- **Both SQLite and PostgreSQL are first-class from day one.**
- **sqlc** generates typed query code for both dialects; generated files are
  checked in and regenerated via `make generate`/`make sqlc`.
- **PostgreSQL driver:** `pgx/v5` (`pgxpool`), used natively by sqlc.
- **SQLite driver:** `modernc.org/sqlite` via `database/sql`, no CGO.
- **Migrations:** goose (library + embedded SQL migrations). Chosen over Atlas
  for minimal friction: plain SQL per dialect, pure Go embeddable runtime,
  simple versioned migrations, no external schema-as-code workflow or cloud
  dependency.
- **Shared behavior tests** run against SQLite always and PostgreSQL when
  `TEST_POSTGRES_URL` is set.

### 7.2 Schema layout and dual-dialect strategy

sqlc does not support one schema/query set for both engines, so:

- `db/schema/{dialect}.sql` + `db/queries/{dialect}/` are dialect-specific.
- `sqlc.yaml` declares two packages:
  - `internal/db/postgres` (`engine: postgresql`, `sql_package: pgx/v5`).
  - `internal/db/sqlite` (`engine: sqlite`, `database/sql`).
- Query files use matching names for conceptually shared queries; dialect
  differences (upserts, FTS, `ON CONFLICT`, JSON, partial indexes) stay inside
  the query files.
- `internal/store/{postgres,sqlite}` implement the same `internal/store`
  interfaces. Handlers/services never see pgx or `*sql.Tx`.
- A transaction is opened through the dialect store implementation
  (`WithTx(ctx, func(tx store.Store) error)`) and passes the native transaction
  into sqlc's `Queries.WithTx(...)` and, where needed, the auth package's bound
  transaction API.
- Keep queries straightforward and put complex orchestration in Go services.

### 7.3 Type conventions

- **Auth user IDs:** UUID strings (`core.ID`) owned by deicod/auth. Forum tables
  referencing users use `uuid REFERENCES users(id)` on PostgreSQL and
  `TEXT REFERENCES users(id)` on SQLite. Go code treats them as `string`.
- **Content IDs:** `int64`. PostgreSQL `BIGINT GENERATED BY DEFAULT AS IDENTITY`;
  SQLite `INTEGER PRIMARY KEY AUTOINCREMENT`.
- **Timestamps:** UTC everywhere, generated in Go and passed explicitly.
  PostgreSQL `timestamptz`; SQLite ISO-8601/RFC3339 text (aligning with the auth
  package's SQLite format). Map to `time.Time` at the store boundary.
- **Booleans:** PostgreSQL `boolean`; SQLite integer 0/1, normalized at store
  boundary.
- **JSON metadata:** PostgreSQL `jsonb`; SQLite `TEXT` containing valid JSON.
- **Soft deletion:** `deleted_at` nullable timestamp + `deleted_by` user ID.
- **Slugs:** ASCII lowercase `[a-z0-9-]`, unique in scope, collision suffix
  `-2`, `-3`, etc. IDs remain authoritative in URLs.

### 7.4 Migrations and startup

- Initialize the auth service first; deicod/auth always applies its own embedded
  migrations for its tables when opened. Then run forum goose migrations up when
  `AUTO_MIGRATE=true` (default, for both the server and `create-admin`). Both
  migration histories coexist in the same database (`goose_db_version` plus
  auth's tracking).
- Never modify auth-owned tables in forum migrations; reference them only via
  foreign keys.
- Forum migrations are embedded and run automatically at startup by default
  (`AUTO_MIGRATE=true`). There is no separate `migrate` subcommand; with
  `AUTO_MIGRATE=false`, operators apply `db/migrations/{sqlite,postgres}`
  externally with goose before starting the binary.
- Migrations are forward-only; production rollbacks use backups and forward
  fixes. Back up the database, media, and secret before upgrading.
- **PostgreSQL 19+** is the baseline and CI/test target (deicod/auth's
  `uuidv7()` default works there). No compatibility shim is planned for older
  PostgreSQL versions.

### 7.5 SQLite runtime settings

- WAL journal mode, `foreign_keys=ON`, `busy_timeout=5000`, `synchronous=NORMAL`.
- For v1 reliability, default the SQLite connection pool to a single connection
  (serialized writers, predictable transactions). WAL permits tuning later for
  higher read concurrency; SQLite is not intended for multi-instance deployment.
- Backups cover the database, `uploads/`, `avatars/`, and `app_secret`. Use
  SQLite's online backup (`.backup`) or stop the server and copy the database
  together with any `-wal`/`-shm` files; see README deployment notes for both
  SQLite and PostgreSQL procedures.

### 7.6 Transactions and auth integration

- Application transactions use the dialect store's `WithTx`; inside it, sqlc
  queries run on the native transaction.
- When an application transaction must also modify auth data (e.g. role change
  plus group membership), use deicod/auth's SQL transaction facilities: `InTx`
  with `pgx.Tx` / `*sql.Tx` and the bound transaction/service operations. For
  SQLite, bind before reads inside a transaction and retry the whole unit on
  `SQLITE_BUSY`; never retry callbacks with side effects internally.
- Cross-domain flows that may send email (registration, password reset) are not
  wrapped in long transactions. Registration idempotently ensures the local
  profile/settings rows and initial Registered group membership exist afterward;
  defaults render acceptably if the follow-up write needs retry. A persisted
  initialization marker distinguishes first-time defaults creation from later
  logins, so an explicitly removed Registered membership is never re-added.
- Creation of a topic/reply, edit, delete, move, split, merge, and moderation
  actions each run in one transaction covering counters, denormalized pointers,
  search index, notifications, and audit records.

## 8. Data Model (Forum-Owned Tables)

The auth package owns `users`, `sessions`, `verification_tokens`,
`password_reset_tokens`, and `email_change_requests`. Forum tables live
alongside them in the same database.

### Identity and settings

- `user_profiles`
  - `user_id` PK/FK `users(id)` ON DELETE CASCADE
  - `avatar_key` nullable, `avatar_updated_at` nullable
  - `bio` text, `location` text, `website` text
  - `signature_md` text
  - `signature_html` text (sanitized Markdown cache, defensively re-sanitized on render)
  - `defaults_initialized` boolean default false (internal initial-membership marker)
  - `last_active_at` nullable timestamp
  - `post_count` integer default 0, `topic_count` integer default 0
  - `created_at`, `updated_at`
- `user_settings`
  - `user_id` PK/FK `users(id)` ON DELETE CASCADE
  - `timezone` text default `UTC`
  - `theme` text default `system` (`system|light|dark`)
  - `posts_per_page` nullable integer (null = site default)
  - `auto_subscribe_own` boolean default true
  - `notify_reply`, `notify_quote`, `notify_mention`, `notify_pm` booleans
    default true
  - `updated_at`
- `site_settings`: `key` PK, `value` text (JSON or scalar), `updated_at`.
  Application code owns defaults/validation.

### Groups and authorization

- `groups`
  - `id` int64 PK; `name` text unique; `slug` text unique
  - `description` text; `is_system` boolean default false
  - `created_at`, `updated_at`
  - Seeds: Guests, Registered, Moderators, Administrators.
- `user_groups`
  - PK (`user_id`, `group_id`), `created_at`
  - Membership changes audited; auth role `admin` always implies effective
    admin permissions (and is kept in sync with Administrators group).
- `global_permissions`
  - PK (`group_id`, `permission`); permission strings:
    `view_members`, `search`, `use_pm`.
- `forum_permissions`
  - PK (`forum_id`, `group_id`, `permission`); permission strings:
    `view`, `post_topic`, `reply`, `attach`, `moderate`.
  - Effective forum permission = permission exists for any of the viewer's
    groups, or for Guests when anonymous. Administrators bypass all checks.
  - A forum is hidden when the viewer lacks `view`.
  - New public forum defaults: Guests = `view`; Registered = `view`,
    `post_topic`, `reply`, `attach`. Private forums grant nothing by default.
    Child forums are seeded from the chosen defaults/permissions at creation;
    permissions do not implicitly inherit at runtime.

### Board structure

- `categories`
  - `id`, `title`, `slug` unique, `description` text, `position` int,
    `is_visible` boolean default true, `created_at`, `updated_at`
- `forums`
  - `id`, `category_id` FK, `parent_forum_id` nullable FK `forums(id)`
  - `title`, `slug` (unique per category), `description` text, `position` int
  - `is_archived` boolean default false
  - counters/pointers (derived, rebuildable): `topic_count`, `post_count`,
    `last_topic_id`, `last_post_id`, `last_post_at`, `last_poster_user_id`
  - `created_at`, `updated_at`
  - Nesting is supported by the model; UI initially targets two levels
    (forum → subforum) with breadcrumbs, guards against cycles and deleting
    non-empty forums.

### Topics, posts, history

- `topics`
  - `id`, `forum_id` FK, `author_user_id` FK users
  - `title`, `slug` (unique per forum)
  - `is_pinned` boolean default false, `pinned_at` nullable
  - `is_locked` boolean default false, `locked_at` nullable
  - `merged_into_topic_id` nullable FK topics (redirect target, soft-merged)
  - `moved_from_forum_id` nullable FK forums
  - `reply_count` int default 0, `view_count` int default 0
  - `next_post_number` int default 2 (first post is 1)
  - `last_post_id`, `last_post_at`, `last_poster_user_id` nullable
  - `deleted_at`, `deleted_by` nullable
  - `created_at`, `updated_at`
- `posts`
  - `id`, `topic_id` FK, `forum_id` FK (denormalized for permissions/search)
  - `author_user_id` FK users, `post_number` int
  - `body_md` text, `body_html` text (sanitized cache)
  - `reply_to_post_id` nullable FK posts (quote/reply target)
  - `edited_at` nullable, `edit_count` int default 0
  - `deleted_at`, `deleted_by` nullable
  - `created_at`, `updated_at`
  - Unique (`topic_id`, `post_number`). Invariant: all posts of a topic share
    the topic's `forum_id`; moves/splits/merges maintain this.
  - Post numbers may contain gaps in the original topic after a split; new
    topics/split targets/merges are renumbered contiguously. Anchors/permalinks
    use post IDs (`#post-{id}`), not numbers.
- `post_revisions`
  - `id`, `post_id` FK, `editor_user_id` FK users
  - `body_md` text, `title` nullable text, `edit_reason` text, `created_at`
  - Snapshot is written before each edit. Visible to moderators.

### Read state, subscriptions, notifications, bookmarks

- `topic_reads`: PK (`user_id`, `topic_id`), `last_read_post_id`,
  `last_read_post_number` nullable, `last_read_at`, `updated_at`
- `forum_reads`: PK (`user_id`, `forum_id`), `last_read_at`, `updated_at`
- `topic_subscriptions`: PK (`user_id`, `topic_id`), `notify_mode` default
  `in_app`, `created_at`
- `forum_subscriptions`: PK (`user_id`, `forum_id`), `created_at`
- `bookmarks`: PK (`user_id`, `topic_id`), `created_at`
- `notifications`
  - `id`, `user_id` FK, `kind` text
    (`reply|quote|mention|pm|moderation`)
  - `actor_user_id` nullable FK users
  - `topic_id`, `post_id`, `conversation_id` nullable
  - `payload` JSON/text, `read_at` nullable, `created_at`
  - Index (`user_id`, `read_at`, `created_at`)

### Private messages

- `pm_conversations`: `id`, `subject`, `created_by_user_id`,
  `created_at`, `updated_at`, `last_message_at`
- `pm_participants`: PK (`conversation_id`, `user_id`), `joined_at`,
  `last_read_at` nullable, `left_at` nullable
- `pm_messages`: `id`, `conversation_id` FK, `sender_user_id` FK,
  `body_md` text, `body_html` text, `deleted_at` nullable, `created_at`
- Permission `use_pm` required; participants-only access enforced in store
  queries/services.

### Attachments and media

- `attachments`
  - `id`, `uploader_user_id` FK, `post_id` nullable FK
  - `original_name`, `storage_key` unique, `mime_type`, `size_bytes`
  - `width`, `height` nullable ints, `checksum_sha256`
  - `created_at`, `deleted_at` nullable
  - `post_id IS NULL` rows are pending uploads; orphan cleanup removes files and
    rows after 24h.
  - Download access joins post → topic/forum and checks `view` permission;
    soft-deleted post/attachment behaves per visibility rules.
- Avatars use `user_profiles.avatar_key` and files under an avatar storage path;
  avatar retrieval is via `/avatars/{userID}`.

### Moderation, reports, bans, audit, ranks

- `reports`: `id`, `reporter_user_id` FK, `target_type` (`post`),
  `target_id`, `reason`, `details` text, `status`
  (`open|resolved|dismissed`), `resolved_by` nullable FK, `resolved_at`
  nullable, `created_at`
- `bans`: `id`, `user_id` nullable FK, `email` nullable, `ip` nullable,
  `reason` text, `expires_at` nullable, `created_by` FK, `revoked_at`,
  `revoked_by` nullable, `created_at`. At least one identifier required.
  Active bans block login, registration, session use, and posting. Applying an
  account ban or a ban on an account's email address revokes that account's
  sessions via the auth management API. IP bans honor trusted-proxy config.
- `audit_log`: `id`, `actor_user_id` FK, `action` text, `target_type` text,
  `target_id` nullable text, `forum_id` nullable, `metadata` JSON/text,
  `created_at`. Covers moderation and admin actions.
- `ranks`: `id`, `title`, `min_posts` int, `created_at`, `updated_at`.

### Search indexes (dialect-specific)

- PostgreSQL: `post_search` (`post_id` PK/FK, `topic_id`, `forum_id`, `title`,
  `body`, generated `tsv` tsvector + GIN index).
- SQLite: `post_search` FTS5 virtual table keyed by rowid = post ID with
  unindexed `topic_id`/`forum_id`, title/body columns, BM25 ranking.
- Maintained transactionally on post create/edit/delete/restore; rebuildable by
  maintenance command. A `LIKE` fallback is acceptable only until FTS5 is
  verified in the pinned modernc SQLite build.

### Counters and invariants

- `forums.topic_count`/`post_count`, `topics.reply_count`,
  `user_profiles.post_count`/`topic_count`, and last-post pointers are derived
  caches updated in transactions and rebuildable.
- Denormalized last-post pointer columns are not foreign-key constrained
  (avoids circular FK issues across SQLite/Postgres); services coordinate
  updates and recomputation.
- Every topic has a non-deleted first post while visible; deleting the first
  post soft-deletes the topic (moderators may restore). Deleted posts do not
  count in reply counts and are excluded from search/feeds. Soft-deleting a
  topic keeps its remaining non-deleted replies (and the topic's derived reply
  count/last-post pointer) for a future restore, while forum and user counters
  exclude the hidden topic and all of its posts.
- Deleting/moving/splitting/merging recomputes affected topics/forums' last-post
  and counters within the same transaction.

## 9. Configuration and Operations

### Environment variables

| Variable | Default | Purpose |
| --- | --- | --- |
| `ADDR` | `:8080` | Listen address |
| `BASE_URL` | `http://127.0.0.1:8080` | Public origin for canonical/email links, CSRF Origin/Referer checks, HSTS, and Secure/`__Host-` cookies |
| `DATABASE_DRIVER` | `sqlite` | `sqlite` or `postgres` (PostgreSQL 19+) |
| `DATABASE_URL` | `file:<DATA_DIR>/gobb.db` | Driver DSN; PostgreSQL requires `postgres://` or `postgresql://` |
| `DATA_DIR` | `./data` | Runtime data root: default SQLite database, `uploads/`, `avatars/`, `app_secret` |
| `APP_SECRET` | auto-generated in `DATA_DIR` | HMAC secret for CSRF tokens and signed flash cookies (32+ bytes); persisted file mode `0600` when unset |
| `AUTO_MIGRATE` | `true` | Apply embedded forum migrations on server/create-admin startup; auth migrations always run |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASS`, `SMTP_FROM`, `SMTP_TLS` | unset / `587` / `false` | Account email settings; empty host selects the development link-logging mailer |
| `MAX_UPLOAD_BYTES` | `10485760` | Process-wide per-file upload cap; attachments/avatars use `min` with their site settings |
| `TRUSTED_PROXIES` | unset | Comma-separated IPs/CIDRs trusted for `X-Forwarded-For`/`X-Real-IP` client IP resolution |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, or `error` |

- Validate and fail fast on invalid config at startup (e.g. Postgres DSN
  missing or not a postgres URL, bad `BASE_URL`, `DATA_DIR` not owned/mode
  `0700`, unwritable `DATA_DIR`, invalid SMTP port/TLS, invalid proxy CIDR, too
  short `APP_SECRET`).
- `DATA_DIR` holds the default SQLite database, `uploads/`, `avatars/`, and
  generated `app_secret`; it is gitignored and must be owner-only.
- SMTP: `SMTP_TLS=true` uses implicit TLS (for example port 465); `false` uses
  opportunistic STARTTLS. SMTP auth auto-discovers when both user and password
  are set; `SMTP_FROM` falls back to `SMTP_USER` and is required for delivery.
  Only account emails are sent (verification, reset, email change
  confirmation/alert), with links built from `BASE_URL`. Empty `SMTP_HOST`
  logs links (including tokens) at info level for development only; SMTP
  delivery never logs tokens or bodies.
- Trusted proxies: forwarding headers are honored only when the direct peer is
  in `TRUSTED_PROXIES`; `X-Forwarded-For` is walked right-to-left skipping
  trusted hops, with `X-Real-IP` fallback. Untrusted forwarding headers are
  ignored.
- `cmd/server` runs dependency wiring, embedded assets, readiness `/healthz`
  (database ping, 503 on failure), graceful `SIGINT`/`SIGTERM` shutdown, and
  closes auth/database resources on exit.

## 10. Security

- **Authentication:** deicod/auth Argon2id, opaque hashed session tokens,
  short-lived verification/reset/change tokens, session revocation on password
  reset and bans.
- **Cookies:** session, CSRF, flash, guest-view, and theme cookies are
  `HttpOnly`, `SameSite=Lax`, `Path=/`, and `Secure` with the `__Host-` prefix
  when `BASE_URL` is HTTPS. `Strict-Transport-Security: max-age=31536000` is
  sent when `BASE_URL` is HTTPS.
- **CSRF:** signed double-submit cookie (HMAC with `APP_SECRET`) plus hidden
  form token or `X-CSRF-Token` header validated on every non-idempotent
  request; also validate `Origin`/`Referer` when present. Multipart bodies use
  the large upload budget only for authenticated write-capable viewers; other
  unsafe requests are capped at 2 MiB before CSRF form parsing.
- **CSP and headers:** strict per-request nonce CSP (`default-src 'none';
  script-src 'self' 'nonce-...'; style-src 'self'; img-src 'self';
  connect-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors
  'none'`), no `unsafe-inline`/`unsafe-eval` and no inline styles, plus
  `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`,
  `Referrer-Policy: same-origin`, and `Permissions-Policy: camera=(),
  microphone=(), geolocation=()`. Uploaded media is served from the app with
  `nosniff` and safe content types/dispositions; consider a separate media
  origin later. Validate all inputs server-side; templates auto-escape by
  default. Markdown sanitized with strict allowlist; never trust stored
  `body_html` unless generated by the sanitizer.
- **Caching:** authenticated HTML and account/admin/search/report pages send
  `Cache-Control: private, no-store`; guest HTML sends `no-cache` with
  `Vary: Cookie`; error responses are `no-store`; embedded assets and avatars
  are `public, max-age=300`.
- **Authorization:** central permission resolution (viewer + groups + forum);
  applied to page loads, partial/fragment endpoints, attachment downloads,
  search results, PM participants, and admin routes. Never rely on hidden UI.
- **Rate limiting / abuse:** in-process fixed-window rate limits for register,
  login, forgot/reset, verification resend, email change, password change,
  search, Markdown preview, posting flood control, uploads, PMs, and reports.
  Limits are configurable in site settings, keyed per user/IP, reset on
  restart, and are process-local; the interface allows a shared backend later.
  Respect trusted proxies for client IP extraction and return `Retry-After` on
  429 responses.
- **Uploads:** content sniffing + allowlist, size/dimension limits, random
  storage keys, path traversal prevention, re-encode/untrusted image handling,
  permission-checked serving, cleanup of orphans.
- **Email/logging:** with SMTP configured, message bodies and token links are
  never logged. Without SMTP (development mailer), verification, reset, and
  email-change links including tokens are logged at info level, so production
  deployments must configure SMTP. `BASE_URL` builds all email links.
- **Secrets:** never commit `APP_SECRET`, SMTP credentials, or database
  credentials; environment or protected data directory only.
- **Audit:** moderation and admin actions recorded with actor, timestamp, target,
  and metadata.

## 11. Testing Strategy

- **Unit tests:** permission resolution matrix, slugs, Markdown sanitizer/XSS
  payloads, mention linking, pagination, notification/subscription selection,
  counter reconciliation logic, upload validation, CSRF/token helpers.
- **Store integration tests:** one shared suite implemented for SQLite (temp
  file, WAL) and PostgreSQL (`TEST_POSTGRES_URL`, skipped if absent); each runs
  migrations from empty and covers CRUD, permissions, transactions, counters,
  search queries, soft delete/restore, split/merge.
- **Auth integration tests:** register/login/verify/reset/email-change/logout
  flows with captured tokens/mailer; cookie flags; admin management; banned user
  handling; role/group sync.
- **HTTP/handler tests:** routes render, redirects/PRG, error states, hidden/
  forbidden permissions, Datastar patch responses, CSRF rejection.
- **Browser tests (Chromium):** Datastar interactions (Markdown preview,
  bookmark/subscription toggles, notification badges, report dialogs, upload
  and write forms), theme persistence, responsive navigation/overflow, reduced
  motion, dialog focus handling, accessibility names, and CSP nonce behavior.
- **End-to-end smoke:** production binary with SQLite covering create-admin,
  admin settings/board setup, registration/verification through the
  development mail link, login/logout, topic+attachment upload and guest
  download, reply/edit, moderation, search, and member settings/profile
  updates; `make test` and `make test-e2e` remain the standard gates. CI runs
  SQLite/Chromium/e2e and PostgreSQL 19 jobs (`.github/workflows/ci.yml`).
- **Regression:** truncated/excerpted content in lists, quote edge cases,
  pagination boundaries, concurrent replies/post numbering, permission-denied
  attachment access.

## 12. Delivery Milestones

1. **Foundation:** config, dual-dialect sqlc/store scaffolding, goose migrations,
   system seeding, auth integration (cookie session adapter, CSRF, mailer),
   `create-admin` CLI, layout/navigation, base templates.
2. **Read board:** categories/forums/topics/posts schema + board data, board
   index, forum topic lists, topic view, pagination, breadcrumbs.
3. **Write and identity:** registration/login/verify/reset flows, profiles,
   preferences, new topic/reply, Markdown preview, edit/revisions, soft delete,
   read/unread tracking.
4. **Moderation and admin:** groups/ACL UI, forum/category admin, moderation
   actions (pin/lock/move/split/merge/report), bans, audit log, admin settings.
5. **Community features:** subscriptions, bookmarks, notifications, PMs, search
   (both dialects), attachments/avatars, ranks, counters maintenance.
6. **Hardening:** rate limits, upload security, accessibility/responsive polish,
   browser/e2e coverage, Postgres CI, documentation.

## 13. Defaults

These defaults are seeded into `site_settings` and are configurable by
administrators at `/admin/settings` unless noted. Numeric settings are stored as
decimal strings; booleans are stored as `true`/`false`. Site identity and
access defaults use the same mechanism: `site.name` (`gobb`), `site.tagline`
(empty), `registration.enabled` (`true`), and `verification.require_email`
(`true`).

### Pagination

| Setting | Default | Meaning |
| --- | --- | --- |
| `pagination.topics_per_page` | `30` | Topics per forum page. |
| `pagination.posts_per_page` | `20` | Default topic posts per page. |
| `pagination.min_posts_per_page` | `5` | Minimum authenticated user override. |
| `pagination.max_posts_per_page` | `100` | Maximum authenticated user override. |

### Ranks

Default ranks are seeded once in ascending post-count order; a user's rank is
the highest threshold met. Administrators can edit or delete them at
`/admin/ranks` without later restarts re-adding the defaults.

| Title | Minimum posts |
| --- | --- |
| New Member | 0 |
| Junior Member | 25 |
| Member | 100 |
| Senior Member | 250 |
| Veteran | 500 |
| Legend | 1000 |

### Posting and rate limits

| Setting | Default | Meaning |
| --- | --- | --- |
| `posting.flood_interval_seconds` | `30` | Minimum seconds between a user's posts/topics. |
| `posting.edit_window_minutes` | `60` | Own-post edit and PM message delete window; `0` means unlimited. Moderators can edit any post. |
| `rate_limit.register_per_hour` | `5` | Registration attempts per client IP. |
| `rate_limit.login_per_minute` | `10` | Login attempts per client IP. |
| `rate_limit.password_reset_per_hour` | `5` | Forgot/reset requests per client IP. |
| `rate_limit.verification_resend_per_hour` | `5` | Resend-verification requests per client IP. |
| `rate_limit.email_change_per_hour` | `5` | Email-change initiation requests per user. |
| `rate_limit.change_password_per_minute` | `5` | Change-password attempts per user. |
| `rate_limit.report_per_hour` | `5` | Reports per user. |
| `rate_limit.pm_per_minute` | `10` | New PM conversations/replies per user. |
| `rate_limit.search_per_minute` | `20` | Searches per client. |
| `rate_limit.markdown_preview_per_minute` | `60` | Markdown preview requests per user/client. |
| `rate_limit.uploads_per_hour` | `30` | Attachment/avatar uploads per user. |

Limits apply per user when authenticated and per client IP otherwise; trusted
proxies participate in client IP extraction. Limiter state is in-process and
resets on restart.

### Uploads, avatars, profiles

| Setting | Default | Meaning |
| --- | --- | --- |
| `uploads.max_attachment_bytes` | `10485760` (10 MiB) | Per-file attachment cap; effective cap is `min(MAX_UPLOAD_BYTES, setting)`. |
| `uploads.max_attachments_per_post` | `5` | Maximum attachments per post. |
| `uploads.avatar_max_bytes` | `2097152` (2 MiB) | Avatar upload cap. |
| `uploads.avatar_max_dimension` | `256` | Stored avatar bounding box in pixels (preserve aspect, no upscaling). |
| `profile.signature_max_length` | `500` | Maximum signature length in characters of Markdown source. |

Allowed attachment types remain JPEG, PNG, GIF, WebP, PDF, plain text, and ZIP;
avatars accept JPEG, PNG, GIF, and WebP (content-sniffed and re-encoded).
Profile fields are bounded server-side: bio 5000 characters, location 200
characters, and website 500 characters as an absolute `http`/`https` URL.

### Locale and formatting

| Setting | Default | Meaning |
| --- | --- | --- |
| `locale.language` | `en` | UI language; v1 ships English only. |
| `locale.default_timezone` | `UTC` | Default per-user timezone when unset. |
| `locale.date_format` | `2006-01-02 15:04` | Go reference time layout for displayed timestamps. |

Users may override timezone (IANA name), theme (`system|light|dark`), and posts
per page within the bounds above.

### Markdown

| Setting | Default | Meaning |
| --- | --- | --- |
| `markdown.allow_images` | `true` | Render and keep Markdown image syntax in rendered output; when false, image elements are filtered from display and previews. |
| `markdown.enable_tables` | `true` | Enable GFM tables. |
| `markdown.enable_task_lists` | `true` | Enable GFM task list checkboxes. |
| `markdown.enable_strikethrough` | `true` | Enable GFM strikethrough. |
| `markdown.linkify` | `true` | Auto-link bare URLs; when false, auto-linked bare URLs render as plain text. |

Stored post and signature HTML keeps the canonical full Markdown render, while display, previews, and excerpts apply the current Markdown options so toggling features hides or restores markup consistently. For example, disabling images or linkification filters existing content on the next render without rewriting stored bodies; re-enabling restores markup from the canonical cache or Markdown source.

### Search

| Setting | Default | Meaning |
| --- | --- | --- |
| `search.min_query_length` | `3` | Minimum trimmed query length. |
| `search.max_query_length` | `200` | Maximum trimmed query length; longer input is rejected or bounded. |
| `search.results_per_page` | `20` | Results per search page. |
| `search.excerpt_length` | `200` | Target plain-text excerpt length in characters around the match. |

Search default sort is relevance; recency is selectable. Excerpts are plain text
from sanitized Markdown with matched terms highlighted using escaped HTML
`<mark>` elements.

## 14. Future Work

- BBCode compatibility/migration tooling (phpBB/vBulletin importers).
- Reactions, polls, @mention autocomplete, drafts/autosave.
- Email digests, RSS/Atom feeds, webhooks, public read-only API.
- Passkeys/OAuth/social login additions on top of deicod/auth.
- S3-compatible storage, CDN/media origin, image proxies/thumbnails.
- Member directory (`/members`) and enforcement of the reserved
  `view_members` global permission.
- Split/merge refinements, topic tags, advanced forum watch modes.
- Multi-instance rate limiting/shared sessions store and horizontal scaling.

## 15. Resolved Decisions

- Product name: **gobb**.
- Single-tenant, one community per installation.
- Markdown only in v1; BBCode later via parser extension point.
- Both SQLite (modernc) and PostgreSQL (pgx) from day one behind shared store
  interfaces; sqlc for queries; goose for migrations.
- PostgreSQL 19+ is the database baseline.
- Auth via `github.com/deicod/auth` v1.4.1, using service APIs directly with
  cookie sessions and custom templ email sender; includes verification resend
  and authenticated password change.
- Local accounts in v1; passkeys/OAuth later.
- Email verification defaults to required; unverified accounts can browse and
  manage their account but cannot write content, report, PM, or upload.
- Reports cover posts only in v1.
- Admin bootstrap uses `server create-admin`. Administrators manage categories
  and forums through `/admin`.
