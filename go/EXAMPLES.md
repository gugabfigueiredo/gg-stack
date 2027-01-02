# Examples

What the guide quotes: one example per kind of program, and one package per pattern.

| Example | What it is | What it shows |
|---|---|---|
| [library/titlefetch](library/titlefetch) | fetches a page and reads its `<title>` | a public API at the module root, options with defaults |
| [api](api) | stores and serves bookmarks; the only owner of the database | concept, store, HTTP boundary, published contract, two binaries sharing packages |
| [worker](worker) | retries page titles that failed when a bookmark was added | a service combining two clients with its own rules, a queue that survives failures, when to acknowledge a message |
| [cli](cli) | adds, gets, lists and exports bookmarks | `main` as a blueprint, commands in a package of their own, flags, exit codes, using a contract, writing a file safely |
| [patterns](patterns) | patterns tied to no technology | saving progress only after the work is safe, saving a change together with the message it owes, living through a source that is down, sharing memory between jobs, setting up and removing only your own, lists in pages and batches that fail in part |
| [httpclient](httpclient) | patterns for clients of HTTP APIs: sessions, limits, failures, retries, remote jobs, time ranges and large answers | one package per pattern, the client of an imaginary API that uses them, and the application that injects its own decisions |
| [temporal](temporal) | patterns for Temporal workflows: fanning out, stopping, cleaning up, resuming, waiting, running for a long time and keeping schedules up to date | one package per pattern, a small workflow that uses some of them, and tests that replay its recorded histories |

A new example is added only when a rule needs a kind of program that isn't here yet. What a pattern is, and what it needs to get in, is in [STYLE.md](STYLE.md#what-a-pattern-is).

```
api/pkg/bookmarkapi/               the contract: wire types and client, used by worker and cli
api/internal/bookmark/             the concept: types, sentinels, rules; declares the interfaces it consumes
api/internal/httpapi/              HTTP boundary; maps sentinels to status codes; /live and /ready
api/internal/sqlstore/             SQLite store with embedded migrations
cli/internal/cli/                  the terminal: picks the command, reads its arguments, prints, sets the exit code
cli/internal/apibookmarks/         gives the commands the bookmarks that the API keeps
worker/internal/titles/            the title refresh
worker/internal/delivery/          decides whether a message is acknowledged or comes back; a pattern no program here uses yet
patterns/progress/                 goes on from a saved position, saved only once the work before it is safe
patterns/owed/                     sends the messages that were saved with a change, until each is settled
patterns/once/                     does the work of a message once, and gives a repeat the first answer
patterns/decide/                   writes a decision only if what it was made on is still true
patterns/since/                    reads what changed since the last run, late items included
patterns/lastknown/                serves the last known value when a newer one can't be had
patterns/memorybudget/             lets jobs run only while their memory fits together
patterns/setup/                    checks before it changes anything, and removes only what it created
patterns/pages/                    a paged list as one sequence of items
patterns/bulk/                     writes in batches and says what became of every item
httpclient/sessionresolver/        replaces a refused session once, for everyone waiting
httpclient/sharedpacer/            one pace for everyone who shares a limit
httpclient/apierror/               one error type for every failed call, with its kind and what the API said
httpclient/retrypolicy/            repeats a request for as long as an injected policy says so
httpclient/remotejob/              starts work the API does on its own time only once, and waits for it
httpclient/timewindow/             cuts a time range into adjacent windows
httpclient/splitting/              cuts in half what an API refuses as too large
httpclient/remoteapi/              what is true of the API
httpclient/internal/remoteclients/ what is true of our system; the small caller of all of them
temporal/fanout/                   runs a workflow's futures on one selector, a few at a time
temporal/stopping/                 cancels everything once and keeps the reason
temporal/cleanup/                  undoes what was taken, also after a cancellation
temporal/outcome/                  an expected refusal as part of an activity's result
temporal/resume/                   an activity that goes on from its last heartbeat
temporal/turns/                    one activity after another, waiting on the workflow's timer
temporal/reconcile/                creates and updates what is declared, and reports what nobody declares
temporal/longrun/                  many tasks in turns, until a new run has to take over
temporal/internal/copying/         a workflow that uses them, with recorded histories
scripts/test.sh                    vets and tests every module, then runs gocheck and the checks below
scripts/check-imports.sh           fails if a package imports what its role does not allow
scripts/check-guide.sh             fails if a snippet in the guide drifts from the code it quotes, or a pattern is missing under Problems
scripts/find-pattern.sh            finds the pattern for a problem, by its tags
scripts/test-find-pattern.sh       checks that every pattern is found
scripts/smoke.sh                   runs all the programs together
```

The modules find each other through `replace` lines in their `go.mod`, so nothing needs publishing. `go install …@version` refuses modules with those lines; run the programs from a checkout.

## Run

```sh
export BOOKMARKS_DB=$PWD/bookmarks.db
go run -C api ./cmd/migrate up
go run -C api ./cmd/server &   # serves on :8080
go run -C worker ./cmd/worker &
go run -C cli ./cmd/bookmarks add https://go.dev
go run -C cli ./cmd/bookmarks list -limit 10
```

Each binary reads only what its job needs.

| Variable | Default | Read by |
|---|---|---|
| `BOOKMARKS_DB` | required | server, migrate |
| `BOOKMARKS_API_URL` | `http://localhost:8080` | worker, bookmarks |
| `BOOKMARKS_ADDR` | `:8080` | server |
| `BOOKMARKS_LOG_LEVEL` | `info` | server, worker |
| `BOOKMARKS_FETCH_TIMEOUT` | `5s` | server, worker |
| `BOOKMARKS_SHUTDOWN_TIMEOUT` | `10s` | server |
| `BOOKMARKS_MAX_LIMIT` | `100` | server |
| `BOOKMARKS_REFRESH_INTERVAL` | `1m` | worker |
| `BOOKMARKS_REFRESH_BATCH` | `20` | worker; the API caps it at `BOOKMARKS_MAX_LIMIT` |
| `BOOKMARKS_FIRST_RETRY` | `1m` | worker; doubles on every failure |
| `BOOKMARKS_MAX_RETRY` | `24h` | worker |

## Test

```sh
scripts/test.sh
```

`temporal` needs no server to be tested. After a deliberate change to what its workflow decides, record new histories next to the old ones; this starts a local server with the `temporal` CLI and stops it again:

```sh
go test -C temporal ./internal/copying -run TestRecordHistories -record v2
```
