# SQL

## Formatting

- **Keywords and types UPPERCASE**, function calls lowercase:
  `CREATE TABLE`, `TEXT NOT NULL`, `TIMESTAMPTZ DEFAULT now()`.
- Column definitions aligned in columns.
- CTEs over nested subqueries: `WITH targets AS (...), merged AS (...)`.
- Two-space indent, short table aliases (`s`, `t`, `m`), a leading `AND` on
  each new line.
- Enums as `CHECK (x IN (...))`; partial unique indexes for conditional
  uniqueness; `IF NOT EXISTS` on DDL.
- Composite keys spelled out: `PRIMARY KEY (account_id, source_id)`.

## Migrations

- dbmate: `YYYYMMDDHHMMSS_snake_description.sql` with `-- migrate:up` and
  `-- migrate:down`. **Every migration has a down.** An irreversible one is
  `SELECT 1;` with a line saying how to roll back (`restore from snapshot`).
- A data rewrite also bumps the row's `updated_at`-style column.
- Design tradeoffs go in a `-- WHY:` line above the statement
  (`-- WHY: UNLOGGED — cache data is disposable, Temporal is the source of truth`).

## Embedded in code

- Placeholders, never string-built values: `$1` (pgx), `@ids` (a warehouse).
- One-line queries inline; multi-line queries as named constants.
- A warehouse with named tables per project: `text/template` only for identifiers (`{{.Project}}.{{.Dataset}}`),
  `MERGE ... USING`, `IN UNNEST(@ids)`.
