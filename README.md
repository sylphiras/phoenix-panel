# Phoenix

**Game server management, reborn.** Phoenix is a modern rewrite of the
[Pterodactyl Panel](https://github.com/pterodactyl/panel): faster, lighter,
nicer to look at, and simple to install, while staying compatible with what
you already run.

> **Status: early development.** 
![Dashboard](docs/screenshots/dashboard.png)

| Console | Files | Schedules |
|---|---|---|
| ![Console](docs/screenshots/console.png) | ![Files](docs/screenshots/files.png) | ![Schedules](docs/screenshots/schedules.png) |
| **Account** | **Admin: server** | **Admin: node** |
| ![Account](docs/screenshots/account.png) | ![Admin server](docs/screenshots/admin-server.png) | ![Admin node](docs/screenshots/admin-node.png) |

## Goals

- **Drop-in compatible.** Uses your existing Pterodactyl MySQL/MariaDB
  database unchanged, your existing eggs, the Application and Client APIs,
  and talks to Wings the way the panel does today. You can switch back.
- **Fast and light.** One static Go binary with the web UI built in. No PHP,
  no queue workers, no Redis requirement.
- **Clean, modern UI.** React + TypeScript + Tailwind.
- **Features Pterodactyl lacks**, added after the compatibility core is done.
- **Easy install.** A one-command install script and migration from an
  existing Pterodactyl panel.
- **Any language.** English by default; adding a language is just adding JSON
  files.

## Roadmap

1. **Foundation** (this milestone): project layout, Pterodactyl-compatible
   database models and migrations, Laravel-compatible encryption, web UI
   shell with i18n, CI.
2. **Compatibility core**: sign in with existing accounts (bcrypt + TOTP),
   users, locations, nodes, allocations, nests and eggs (import/export), servers,
   the Application API (`/api/application`), the Client API (`/api/client`),
   and the Wings protocol (`/api/remote`, JWT websockets).
3. **New UI and features.**
4. **Installer and migration** from an existing Pterodactyl panel.

## Stack

| Part      | Choice                                       | Why |
|-----------|----------------------------------------------|-----|
| Backend   | Go, [chi](https://github.com/go-chi/chi), [sqlx](https://github.com/jmoiron/sqlx) | A single static binary makes installs trivial; low memory use; strong concurrency for console websockets. Wings is written in Go too. |
| Database  | MySQL 8 / MariaDB 10.11+                      | Same database as Pterodactyl, same schema. |
| Frontend  | React 19, TypeScript, Vite, Tailwind CSS 4   | Fast builds, typed code, easy theming. |
| i18n      | [i18next](https://www.i18next.com/) + react-i18next | Mature, pluralisation, right-to-left support, typed keys. |

## How compatibility works

- **Schema.** `internal/database/migrations/0001_pterodactyl_baseline.sql`
  is the upstream Pterodactyl schema. On an **empty** database Phoenix
  creates it (including Laravel's `migrations` rows, so Pterodactyl could
  also run on it). On an **existing Pterodactyl** database Phoenix detects the
  install and records the baseline as applied **without changing anything**.
  Phoenix tracks its own migrations in a separate `phoenix_migrations` table
  and never edits Laravel's `migrations` table. Any future Phoenix tables use
  a `phoenix_` prefix.
- **Models.** `internal/models` has a struct for every Pterodactyl table,
  with identical column names. A test checks every model against the schema.
- **Encryption.** Pterodactyl encrypts node tokens, database passwords, API
  key tokens and TOTP secrets with Laravel's `APP_KEY`.
  `internal/crypto/laravel` reads and writes that exact format, so Phoenix
  just needs the same `APP_KEY`.
- **Configuration.** Phoenix reads the same `.env` keys as Pterodactyl
  (`APP_KEY`, `APP_URL`, `DB_*`), so an existing `.env` works as is.
- **API errors** use Pterodactyl's `{"errors":[{"code","status","detail"}]}`
  format.

## Development

Requirements: Go 1.26+, Node.js 22+, and a MySQL or MariaDB server.

```bash
cp .env.example .env          # then fill in DB_* (and APP_KEY for an existing install)

# Backend on :8080 (creates or adopts the schema on start)
make dev

# Frontend with hot reload on :5173, proxying /api to :8080
cd web && npm install && npm run dev
```

Build a single binary with the UI embedded:

```bash
make build
./bin/phoenix serve           # or: ./bin/phoenix migrate
```

### Tests

```bash
make test
```

Database tests run when `PHOENIX_TEST_DSN` points at a **disposable**
database (all its tables are dropped):

```bash
PHOENIX_TEST_DSN='user:pass@tcp(127.0.0.1:3306)/phoenix_test?multiStatements=true&parseTime=true' go test ./...
```

CI runs them against MariaDB 10.11, MariaDB 11.4 and MySQL 8.0.

## Adding a language

1. Copy `web/src/locales/en/` to `web/src/locales/<code>/`, for example
   `de` or `pt-BR`.
2. Translate the values in the JSON files (keep the keys).
3. Run `npm run i18n:check` in `web/` to see anything still missing.

That's it: the language appears in the switcher automatically, with its
native name. Missing keys fall back to English, and right-to-left languages
flip the layout.

## Project layout

```
cmd/phoenix/            entry point: serve, migrate, version
internal/config/        .env loading (Pterodactyl-compatible keys)
internal/crypto/laravel Laravel APP_KEY encrypter
internal/database/      connection and migrator, migrations/*.sql
internal/models/        structs for every Pterodactyl table
internal/server/        HTTP routes
internal/webui/         embeds the built frontend
web/                    React + TypeScript frontend
```

## License

MIT, see [LICENSE](LICENSE). The baseline schema is derived from the
Pterodactyl Panel (MIT), see [NOTICE](NOTICE). Phoenix is not affiliated with
the Pterodactyl project.
