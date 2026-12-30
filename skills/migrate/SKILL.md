---
name: migrate
description: Manage Postgres DB migrations with dbmate. Use when adding/altering tables, running migrations against local postgres, or generating new migration files.
type: skill
---

# migrate

Migration tool is `dbmate` against Postgres.

## Configuration

| Env var | Default | Controls |
|---|---|---|
| `MIGRATE_DIR` | `./db/migrations` | Migrations directory, relative to the service root. |
| `MIGRATE_PSQL_CMD` | `psql "$DATABASE_URL"` | The recommended way to open a shell on the local DB. |

## Common commands

From the service root:

```bash
dbmate --migrations-dir "${MIGRATE_DIR:-./db/migrations}" new <descriptive_name>   # create a new migration
dbmate --migrations-dir "${MIGRATE_DIR:-./db/migrations}" up                       # apply pending migrations to local DB
dbmate --migrations-dir "${MIGRATE_DIR:-./db/migrations}" rollback                 # revert the last migration
dbmate --migrations-dir "${MIGRATE_DIR:-./db/migrations}" status                   # show pending/applied
```

Local DB connection comes from `DATABASE_URL` in `.env`. If unset, `dbmate` errors with "missing DATABASE_URL".

## Inspecting local DB

```bash
$MIGRATE_PSQL_CMD        # the recommended path, when set
psql "$DATABASE_URL"     # direct
```

## Migration conventions

- Name files descriptively: `add_orders_status_column`, not `update_orders`.
- One concern per migration. Don't bundle a column add with an index add unless they're inseparable.
- Always write the `-- migrate:down` reverse step. dbmate generates the skeleton — fill it in.
- Test rollback locally (`up` → `rollback` → `up` again) before pushing.

## Schema in production

Migrations are applied automatically by the service's deploy pipeline. Don't edit applied migrations after merge — write a new one.
