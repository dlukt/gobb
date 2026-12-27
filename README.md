# gobb

gobb is a self-hosted forum with categories, topic discussions, private messages, and an administration panel. It runs as a single Go binary backed by SQLite or PostgreSQL.

[Quick start](#quick-start) · [Forum tour](#forum-tour) · [Documentation](#documentation)

![gobb’s board index showing Community and The Workshop, a nested Build Logs forum, topic and post counts, and the latest posts](docs/screenshots/board-index.webp)

*The board index of the demo community used in this tour.*

## Quick start

Install Go 1.27.5 or newer and Make. Clone the repository, then build and start the forum.

```sh
git clone https://github.com/dlukt/gobb.git
cd gobb
make build
ADDR=127.0.0.1:8080 ./bin/server
```

Open [gobb on port 8080](http://127.0.0.1:8080/). The first run creates a SQLite database in `data/` and opens with a **Community** category, a **General Discussion** forum, and a pinned welcome topic.

### Bootstrap the first administrator

Run this from the same checkout in another terminal. If you set a custom data directory or database, use the same settings here.

```sh
./bin/server create-admin
```

Sign in with the account you created and open **Administration**. See the [administrator setup guide](docs/OPERATIONS.md#bootstrap-the-first-administrator) for non-interactive setup and account recovery.

## Forum tour

### Browse topics

Open a forum to see pinned and unread topics, reply counts, and recent activity. Search across the board to find posts by keyword.

![Build Logs topic list with a pinned guide, unread topics, and a New topic button](docs/screenshots/forum-topics.webp)

### Join a discussion

Reply to a topic, quote a post, or bookmark a conversation to revisit it. Subscribe to topics or forums for updates, and use private messages to talk with another member.

![Three posts in a workbench build discussion, with bookmark, subscribe, quote, and report controls](docs/screenshots/topic-discussion.webp)

### Compose with Markdown

The topic composer previews formatting as you type. Attach images or files before publishing. The composer below uses the dark theme.

![Dark-theme topic composer with Markdown source, an attachment field, and a rendered preview of a tool rack plan](docs/screenshots/markdown-composer.webp)

### Administer the board

Organize categories and subforums, manage users and group permissions, and adjust site settings. Moderators can review reports and move, split, or merge topics. The admin panel includes an audit log and maintenance tools.

![Administration panel showing the Registered group’s permission matrix for viewing, posting, replying, attaching files, and moderating each forum](docs/screenshots/admin-permissions.webp)

## Documentation

- [Self-hosting and operations](docs/OPERATIONS.md) covers configuration, email delivery, PostgreSQL, reverse proxies, backups, and administrator recovery.
- [Development guide](docs/DEVELOPMENT.md) covers the project layout, local development and tests, UI components, and customizing a fork.
- [Forum specification](docs/SPEC.md) describes the features, routes, permissions, architecture, and data model.

## License

Released under the [MIT License](LICENSE).
