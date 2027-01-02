# Style guide

How we write Go: patterns, architecture and handling failure. Each directory here is one example: `library`, `api`, `worker` and `cli` are named for the kind of program they show, `patterns` holds patterns tied to no technology, `httpclient` those for clients of HTTP APIs and `temporal` those for Temporal workflows. Rules quote them; [check-guide.sh](scripts/check-guide.sh) fails when a quote drifts from its source. Dependencies are out of scope: the rules hold with any logger, router, driver or test library.

*over* names what a rule beat where the code it came from disagreed.

## Principles

- **First, do no harm — in what we commit, push, and run for real.**
  - *In shipped code:* never guess across harm that can't be undone — money, messages, lost data, or state that isn't ours. When a call's outcome is unknown or a question under "Ask first" stays open, change nothing irreversible, keep the saved state intact, and ask (or stop and report when nobody can answer).
  - *With this guide:* this guide exists to prevent bugs and drift, never to degrade a working codebase or force an ill-fitting design. In an existing repo with established conventions (`3+` places or a linter/architecture choice), the repo's conventions outrank this guide. If a valid rule or pattern conflicts with a confirmed constraint and obeying it would cause harm, data risk, or needless cost, **neither obey blindly nor deviate silently** — stop and challenge it (see [When a rule or pattern does harm here](#when-a-rule-or-pattern-does-harm-here)). A rule here that causes harm in practice is amended or removed immediately.
- **Investigate like Dr. House — stress-test to see where and how it breaks.**
  - Assumptions, polite docs, and passing happy-path tests lie. During investigation and verification — inside a disposable copy, local stand-in, or safe trial where probing causes no real-world harm — actively provoke failure instead of reading passively.
  - Rule out competing causes by falsification and push every seam until it breaks (or shows where it will break next): cut responses short, lose answers after side effects, kill and restart mid-operation, replay duplicates, hit rate/size/TTL limits, and race concurrent callers. Only what survives adversarial provocation is ready for the Hippocratic bar of commit and push.

## How it is enforced

- **A rule has an implementation here**: code it quotes, or a check that fails without it. A rule that has neither is missing its code, or it is too rigid and really a pattern for one problem. Add the code or change the rule.
- **Checks** cover what a script can decide: imports, quotes, migrations, what is never allowed.
- **Review** covers the rest, adversarially: compare new code with the closest code here and make every difference justify itself. Work out what the code is meant to accomplish first; a difference that serves its purpose stands.
- **A trial is an offer.** Review doesn't hold code to it, see Status below.
- **How a line is written has no rules.** Naming, wording, branches and layout are grammar, and whoever writes the code knows it. Something comes back in here only when agents keep getting it wrong.

## What a pattern is

A pattern is a complete solution for a problem that has been solved. It is written down after the solution delivered, and found again by its problem. When it stops solving the problem, it is changed.

- **The problem is general, the constraints make it specific.** Describe what goes wrong, without the technology or the use: a list in pages is the same problem from an API, a database or a file.
- **A constraint is a fact about the case at hand**: how another system answers, what does harm, a rule of the business. Once confirmed it is as hard as any other. Look it up or test it; ask a person for a rule of the business. The pattern names it, the project supplies it.
- **How another system behaves is a question until something answers it.** A pattern lists the questions its problem brings under "Ask first", each with what depends on the answer; it never states the answer. The system at hand may raise more. One that stays open isn't filled in silently.
- **A constraint that changes the solution leads to a pattern that specializes this one.** One that changes a value is under "Yours to decide".
- **A pattern made of others points to them** and holds only what they can't know: their order, what passes between them, and what happens when one fails halfway.
- **Where a general pattern has "What goes wrong", a pattern that specializes it says how it treats each failure named there**, under the same names. Match a new bug to one of these names first. If it fits, the missing test belongs there; if not, it may be a new failure, and is not yet a new pattern.
- **A rule steers towards a solution.** It says what to do, and then, if it helps, what that avoids. One that only forbids leaves its reader to invent the way forward: it is a bad rule, and is changed until it shows one.
- **What a new constraint breaks gets a specialization; what was wrong is changed for everyone.**

## When gg-stack has no answer

A case is uncovered when it needs a choice of pattern, architecture or failure handling that neither this guide, the code it quotes nor the repo at hand settles. Don't pick silently: stop before writing that part and ask the human, with a proposal ready to accept.

```
gg-stack doesn't cover: <the case, in one sentence>
Here it has to:         <what the code is meant to accomplish>
Closest in gg-stack:    <file:line, and why it doesn't fit>
Proposal:               <the rule in one line, over a short snippet>
Instead of:             <the best alternative, and what it would cost>
Proven when:            <what would show that it works here>
```

- One case per prompt, one recommendation. Line-level style never needs one.
- Accepted: build it in the repo at hand and leave gg-stack alone. It has to solve the problem there first; then it comes here as a trial, with the code that shows it.
- An evaluation or a sweep for patterns works the other way round: the code it compares already runs, so the decision is made here first and applied where the code lives.
- Only when you run where nobody can answer: follow the closest pattern and put the proposal in the final report. Not when a wrong choice does harm that can't be undone: then change nothing, and report.

## When a rule or pattern does harm here

When `gg-stack` does have a valid rule or pattern for the problem, silent deviation is forbidden — and blind obedience when a confirmed constraint makes that rule or pattern harmful or demonstrably worse is forbidden too. Stop before writing that part and convince the human:

```
gg-stack rule/pattern:  <file:line or pattern name>
Conflicts here with:    <confirmed constraint or repo convention, with source>
Harm if obeyed:         <what breaks, leaks, repeats, or costs unnecessarily>
Proposal:               <the deviation or specialization, over a short snippet>
Proven when:            <the test or measurement that proves it outperforms the rule here>
```

- Accepted for this repo only: document the external constraint with a `WHY:` comment in the code.
- Accepted as a general gap: specialize or amend the pattern here so the next case doesn't hit the same trap.
- Where nobody can answer: if obeying could do irreversible harm, stop and report without executing the harmful path; if the difference is only cost or convenience, follow the valid rule and put the challenge in the final report.

## What stays out

gg-stack keeps the problem and its solution, never where they came from.

**Nobody can tell from gg-stack whose code taught it something.** [check-names.sh](scripts/check-names.sh) looks for private names in files, paths, commits and tags. A script can't see the rest, so before anything comes in, ask:

- Would the problem make sense to somebody in another trade? State it with "a program", "a source", "an item"; if it only makes sense with the business explained, it is a business rule and stays where it is.
- Is the example made up? Write its code new, for an imaginary system. Renaming what was copied isn't enough.
- Do the numbers, states, field names and error texts belong to the example? A real limit or a real status list gives its owner away as surely as a name.
- Does the commit message say what the pattern does, and not where it was found?

Where a pattern was found is worth knowing, to judge whether it has worked in two places. Keep that outside gg-stack, with the work it came from.

## Status

- **Trial**: has solved a real problem in one place, or a human asked to try it out; its entry says when it isn't proven yet. Use it where the problem is the same, and say so when it doesn't hold up.
- **Valid**: has worked in at least two places, or a human promoted it from trial. New code follows it.

Nothing else comes in unproven. What isn't marked is valid. A trial that fails is removed, not kept as a warning.

## Errors

**Return what you know; the caller adds what it knows.**
[api/pkg/bookmarkapi/client.go:131](api/pkg/bookmarkapi/client.go#L131)
```go
resp, err := c.http.Do(req)
if err != nil {
	return fmt.Errorf("send request: %w", err)
}
```

**A library prefixes its errors with its name.** Its caller may not know which dependency failed.
[library/titlefetch/client.go:59](library/titlefetch/client.go#L59)
```go
resp, err := c.http.Do(req)
if err != nil {
	return "", fmt.Errorf("titlefetch: send request: %w", err)
}
```

**Translate driver errors into the concept's sentinels in the store.**
[api/internal/sqlstore/store.go:55](api/internal/sqlstore/store.go#L55)
```go
switch {
case errors.Is(err, sql.ErrNoRows):
	return 0, bookmark.ErrDuplicate
case err != nil:
	return 0, fmt.Errorf("insert bookmark: %w", err)
}
```

**Map sentinels to transport codes at the boundary, with `errors.Is`.**
[api/internal/httpapi/handler.go:227](api/internal/httpapi/handler.go#L227)
```go
switch {
case errors.Is(err, errBadRequest), errors.Is(err, bookmark.ErrInvalidURL),
	errors.Is(err, bookmark.ErrEmptyTitle), errors.Is(err, bookmark.ErrNoNextTry):
	return http.StatusBadRequest
case errors.Is(err, errTooLarge):
	return http.StatusRequestEntityTooLarge
case errors.Is(err, bookmark.ErrNotFound):
	return http.StatusNotFound
```

**Log an error or return it, never both. The boundary logs.** *over* log-and-return
[api/internal/httpapi/handler.go:243](api/internal/httpapi/handler.go#L243)
```go
status := statusOf(err)
if status == http.StatusInternalServerError {
	h.log.ErrorContext(r.Context(), "request failed", "method", r.Method, "path", r.URL.Path, "error", err)
```

**A sentinel keeps its cause when the cause says more.** `sql.ErrNoRows` adds nothing to `ErrNotFound`; why a URL couldn't be read does.
[api/internal/bookmark/service.go:143](api/internal/bookmark/service.go#L143)
```go
if err != nil {
	return nil, fmt.Errorf("%w: %w", ErrInvalidURL, err)
}
```

**A non-2xx response reads the body into the error.**
[library/titlefetch/client.go:65](library/titlefetch/client.go#L65)
```go
if resp.StatusCode/100 != 2 {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	return "", &StatusError{
		Code:   resp.StatusCode,
		Reason: string(bytes.TrimSpace(body)),
		Wait:   retryAfter(resp.Header, c.opts.Now()),
	}
}
```

**Except where credentials travel: there the error leaves the API's words out.** A token endpoint can echo what it was sent, and errors end up in logs.
[httpclient/remoteapi/client.go:98](httpclient/remoteapi/client.go#L98)
```go
// WHY: token endpoints can echo the credentials they were sent, and errors end up in logs.
refusal.Code, refusal.Message = "", ""
return Token{}, fmt.Errorf("remoteapi: exchange token: %w", refusal)
```

## Handling failure

**Fail at startup, not on the first request.** Bad config or a stale schema stops the program before it serves anything.
[api/cmd/server/main.go:45](api/cmd/server/main.go#L45)
```go
if err := store.RequireCurrent(ctx); err != nil {
	return fmt.Errorf("check schema: %w", err)
}
```

**Decide what the caller can do without; log it and carry on.** Everything else is returned.
[api/internal/bookmark/service.go:70](api/internal/bookmark/service.go#L70)
```go
if title, err := s.fetcher.Title(ctx, bm.URL); err != nil {
	// WHY: a page without a reachable title is still worth bookmarking; the host stands in until its title is set.
	s.log.WarnContext(ctx, "title fetch deferred", "url", bm.URL, "error", err)
} else {
```

**One bad item can't block the rest.** Tell an item's failure from the system's: give the item a later turn and go on, or stop and return the error. A queue sorted only by age lets a few dead items fill every batch.
[worker/internal/titles/titles.go:81](worker/internal/titles/titles.go#L81)
```go
switch {
case errors.Is(err, bookmarkapi.ErrInvalid):
	if err := r.deferTitle(ctx, b, err); err != nil {
		return refreshed, err
	}
case err != nil:
	return refreshed, fmt.Errorf("set title %d: %w", b.ID, err)
```

[api/internal/sqlstore/store.go:92](api/internal/sqlstore/store.go#L92)
```go
WHERE title_fetched_at IS NULL
	AND (title_next_try_at IS NULL OR title_next_try_at <= ?)
ORDER BY title_next_try_at NULLS FIRST, id
LIMIT ?`
```

**An item leaves the queue only after its work is saved.** Saving the title is what takes the bookmark off the list, so a crash halfway means doing it again, never losing it. The work has to be safe to repeat. For work read in order from a position: [save progress after the work](guide/save-progress-after-the-work.md).
[api/internal/sqlstore/store.go:101](api/internal/sqlstore/store.go#L101)
```go
const q = `UPDATE bookmarks SET title = ?, title_fetched_at = ? WHERE id = ?`
```

**The client says what kind of failure it was; the owner of the work decides when to retry.** A retry built into the client multiplies with every retry above it, and holds a worker while it waits. When the client's transport is still the best place to repeat a request, the owner injects the decision: [injected retry](guide/injected-retry.md).
[library/titlefetch/errors.go:11](library/titlefetch/errors.go#L11)
```go
type StatusError struct {
	Code   int
	Reason string
	Wait   time.Duration
}
```

[worker/internal/titles/titles.go:109](worker/internal/titles/titles.go#L109)
```go
if hint, ok := errors.AsType[retryHint](cause); ok {
	delay = max(delay, hint.RetryAfter())
}
return min(delay, r.opts.MaxRetry)
```

**Check `ctx.Err()` before blaming the item.** Otherwise a shutdown marks healthy work as failed.
[worker/internal/titles/titles.go:70](worker/internal/titles/titles.go#L70)
```go
if ctx.Err() != nil {
	return refreshed, fmt.Errorf("fetch titles: %w", ctx.Err())
}
```

**Every outbound client has a timeout, even when nobody sets one.** `http.Client` waits forever by default, and one silent server then holds everything behind it.
[api/pkg/bookmarkapi/client.go:37](api/pkg/bookmarkapi/client.go#L37)
```go
if opts.Timeout <= 0 {
	opts.Timeout = defaultTimeout
}
```

**Limit everything read from outside.** Requests and responses alike, with a distinct error when a caller goes over.
[api/internal/httpapi/handler.go:178](api/internal/httpapi/handler.go#L178)
```go
err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(v)
```

**A contract includes its failures.** The client turns status codes into sentinels, so callers can tell a rejected request from a broken service without reading text.
[api/pkg/bookmarkapi/errors.go:9](api/pkg/bookmarkapi/errors.go#L9)
```go
var (
	ErrInvalid   = errors.New("invalid request")
	ErrNotFound  = errors.New("not found")
	ErrDuplicate = errors.New("already exists")
	ErrStalled   = errors.New("paging stalled")
)
```

**A loop that waits selects on `ctx.Done()`.**
[worker/cmd/worker/main.go:56](worker/cmd/worker/main.go#L56)
```go
select {
case <-ctx.Done():
	log.InfoContext(ctx, "worker stopping")
	return
case <-ticker.C:
}
```

**Every goroutine has a way to finish.** The buffer lets this one end even when nobody reads its result.
[api/cmd/server/main.go:57](api/cmd/server/main.go#L57)
```go
errc := make(chan error, 1)
go func() { errc <- srv.ListenAndServe() }()
```

**Detached work gets its own deadline, and something waits for it.** `WithoutCancel` alone can run forever; a goroutine nobody waits for is lost when the program exits.
[api/cmd/server/main.go:68](api/cmd/server/main.go#L68)
```go
shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
defer cancel()
if err := srv.Shutdown(shutdownCtx); err != nil {
	return fmt.Errorf("shutdown: %w", err)
}
```

**Stop in order: take nothing new, wait for what runs, cut off what takes too long, and close last what it writes to.** Closed earlier, work that was nearly done can't record its result and is done again. Here `Shutdown` does the first two, and the store is closed after it. When its time is up it returns while handlers still run, and the end of the program cuts them off. Work that has to hear of it gets a context that is cancelled then, and a short time to return before the close.
[api/cmd/server/main.go:40](api/cmd/server/main.go#L40)
```go
store, err := sqlstore.Open(ctx, cfg.DBPath)
if err != nil {
	return fmt.Errorf("open store: %w", err)
}
defer store.Close()
```

**A failed close is a failed write.** The last bytes may only reach the disk on `Close`, so a writer returns its error, and nothing counts as written before that. Where `Close` publishes the output, a failed write aborts instead. `defer Close()` is for what was only read, or what confirmed each write already, such as a database.
[cli/internal/cli/handler.go:103](cli/internal/cli/handler.go#L103)
```go
writeErr := printAll(file, bookmarks)
return errors.Join(writeErr, file.Close())
```

**Readiness checks what the program depends on; liveness only the program.** A liveness check that asks the database restarts every healthy copy when the database is down.
[api/internal/httpapi/handler.go:58](api/internal/httpapi/handler.go#L58)
```go
func (h *Handler) live(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}
```

[api/internal/httpapi/handler.go:63](api/internal/httpapi/handler.go#L63)
```go
ctx, cancel := context.WithTimeout(r.Context(), readyTimeout)
defer cancel()
if err := h.db.Ping(ctx); err != nil {
```

## Logging

**JSON to stdout; `"error"` is the key for errors.** *over* `"err"`
[api/cmd/server/main.go:31](api/cmd/server/main.go#L31)
```go
log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
```

## Types

**Tests control time without a package-level clock.** *over* a package-level `var timeNow = time.Now`, which tests that run together change for each other. How depends on what the time is for:

- **Waiting, pacing, deadlines:** call `time` directly and test inside `synctest`. An injected `Now` can't make a sleep end sooner.
[httpclient/sharedpacer/pacer_test.go:80](httpclient/sharedpacer/pacer_test.go#L80)
```go
start := time.Now()
time.AfterFunc(500*time.Millisecond, func() { pacer.Pause(10 * time.Second) })
require.NoError(t, pacer.Wait(t.Context()))
assert.Equal(t, 10500*time.Millisecond, time.Since(start))
```

- **One calculation:** pass `now` in.
[httpclient/apierror/read.go:31](httpclient/apierror/read.go#L31)
```go
func RetryAfter(h http.Header, now time.Time) time.Duration {
```

- **The time is part of the result:** saved, compared or returned. Inject `Now`.
[api/internal/bookmark/service.go:56](api/internal/bookmark/service.go#L56)
```go
if opts.Now == nil {
	opts.Now = time.Now
}
```

**`New…` returns a ready value; an options struct, its zero fields defaulted inside.** *over* bare `New`
[library/titlefetch/client.go:35](library/titlefetch/client.go#L35)
```go
func NewClient(opts Options) *Client {
	if opts.Timeout <= 0 {
		opts.Timeout = defaultTimeout
	}
```

**Small interfaces, declared by the consumer.** *over* provider-side `IStore`
[api/internal/bookmark/service.go:27](api/internal/bookmark/service.go#L27)
```go
type TitleFetcher interface {
	Title(ctx context.Context, pageURL string) (string, error)
}
```

**Share types by meaning, never by shape.** A wire response and a concept value stay separate even with matching fields; map at the boundary.
[api/internal/httpapi/handler.go:252](api/internal/httpapi/handler.go#L252)
```go
func toResponse(b bookmark.Bookmark) bookmarkapi.Bookmark {
	return bookmarkapi.Bookmark{ID: b.ID, URL: b.URL, Title: b.Title, TitleTries: b.TitleTries, CreatedAt: b.CreatedAt}
}
```

**A tiny struct fits a third-party client to our interface.**
[temporal/internal/copying/schedules.go:48](temporal/internal/copying/schedules.go#L48)
```go
type Schedules struct {
	client client.ScheduleClient
}
```

## Packages

**Name a package after what it provides, never after its layer.** *over* `domain/ service/ adapter/`
```
library/titlefetch/                library: fetch a page, read its title
api/internal/bookmark/             concept: types, sentinels, rules
api/internal/httpapi/              adapter: the HTTP boundary
api/internal/sqlstore/             adapter: the SQLite store
api/pkg/bookmarkapi/               contract: wire types and client
worker/internal/titles/            service: refreshes missing titles
cli/internal/cli/                  frontend: the commands and the terminal
cli/internal/apibookmarks/         adapter: gives the commands the API's bookmarks
httpclient/sessionresolver/        pattern: keep a session working
httpclient/remoteapi/              library: one outside API
httpclient/internal/remoteclients/ assembly: that API, for our users
```

**A package is self-contained, like a small service.** Everything it declares can be built from the standard library, its own types and interfaces it declares itself. It asks for what it needs in its own words; whoever provides it imports the asker, never the other way round.
[cli/internal/cli/handler.go:20](cli/internal/cli/handler.go#L20)
```go
type Bookmarks interface {
	Add(ctx context.Context, pageURL string) (Bookmark, error)
	Get(ctx context.Context, id int64) (Bookmark, error)
	List(ctx context.Context, limit int) ([]Bookmark, error)
	All(ctx context.Context) iter.Seq2[Bookmark, error]
}
```

Only an adapter between two packages knows both. It does nothing but translate:
[cli/internal/apibookmarks/bookmarks.go:52](cli/internal/apibookmarks/bookmarks.go#L52)
```go
func shown(b bookmarkapi.Bookmark) cli.Bookmark {
	return cli.Bookmark{ID: b.ID, URL: b.URL, Title: b.Title}
}
```

Besides adapters, only what is made to join packages imports them: an assembly, and a library built on patterns. New code follows this rule. In `worker` and `api`, a service and the handlers still import the types of another package; don't copy that.

**An adapter exposes one IO frontier and decides nothing.** It knows its API or database: protocol, limits, errors. It selects what to expose; what a result means is the caller's decision. A page without a title is an empty title, not a failure.
[library/titlefetch/client.go:79](library/titlefetch/client.go#L79)
```go
m := titleTag.FindSubmatch(page)
if m == nil {
	return "", nil
}
```

**The client owns paging.** Callers range over items and never see a cursor. An error is the last value, and a cursor that stops advancing is one: otherwise the loop never ends. For any list with cursors: [pages as a sequence](guide/pages-as-a-sequence.md).
[api/pkg/bookmarkapi/client.go:75](api/pkg/bookmarkapi/client.go#L75)
```go
if last != 0 && b.ID >= last {
	yield(Bookmark{}, fmt.Errorf("%w: bookmark %d came after %d", ErrStalled, b.ID, last))
	return
}
```

**A service aggregates: adapters plus business rules.** It reaches adapters through interfaces it declares. Here it combines the bookmarks API with a page fetcher, and decides that a page without a title keeps its current one.
[worker/internal/titles/titles.go:80](worker/internal/titles/titles.go#L80)
```go
err = r.bookmarks.SetTitle(ctx, b.ID, cmp.Or(title, b.Title))
```

**Rules over one concept live in its package; rules that combine it with something else get their own, named for what it provides.**
```
api/internal/bookmark/   what a bookmark is, and when it is valid
worker/internal/titles/  when a bookmark's title is fetched again, and when to give up for now
```

**Imports follow the role.** A concept and a contract import nothing of ours; a service may import concepts and contracts, as `worker` does, though new ones declare their own types; an adapter may import all of those and services, never another adapter; it may import a frontend to give it what it asks for. A frontend imports nothing of ours. A pattern imports nothing of ours; a library may use patterns; an assembly joins both. Enforced by [check-imports.sh](scripts/check-imports.sh).

**A package that needs behaviour from outside declares the interface.** The concept asks for a title without knowing who fetches it, so no import can turn into a cycle.
[api/internal/bookmark/service.go:27](api/internal/bookmark/service.go#L27)
```go
type TitleFetcher interface {
	Title(ctx context.Context, pageURL string) (string, error)
}
```

**Private hides how a package works; `internal/` limits who it has promised to.** Export a name when it is part of what the package offers and another package uses it; same-package tests don't count. Packages start in `internal/`; move one out when another module needs it and you accept keeping it stable.
[api/internal/sqlstore/store.go:19](api/internal/sqlstore/store.go#L19)
```go
type Store struct {
	db *sql.DB
}
```

**Hiding a helper doesn't justify a package.** A lowercase name in the package that uses it is hidden enough.
[api/internal/sqlstore/store.go:155](api/internal/sqlstore/store.go#L155)
```go
type scanner interface {
	Scan(dest ...any) error
}
```

**A service publishes its contract, not its code.** When another program needs it, wire types and a concrete client go in `pkg/<name>`, named for what they provide. It never imports `internal/`. The server encodes the same types the client decodes, so the two can't drift.
[api/pkg/bookmarkapi/client.go:46](api/pkg/bookmarkapi/client.go#L46)
```go
func (c *Client) Add(ctx context.Context, pageURL string) (Bookmark, error) {
	return answer[Bookmark](ctx, c, http.MethodPost, "/bookmarks", AddRequest{URL: pageURL})
}
```

**A library's public API is its root package.** No `pkg/`. It can't see its callers, so what they may tune is an exported option with a working default.
[library/titlefetch/client.go:23](library/titlefetch/client.go#L23)
```go
type Options struct {
	Timeout   time.Duration
	MaxBytes  int64
	UserAgent string
	Now       func() time.Time
}
```

## Programs

**One responsibility per binary; binaries share packages.** Operator actions get their own.
```
api/cmd/server/       serves requests
api/cmd/migrate/      changes the schema: up, down
worker/cmd/worker/    refreshes titles
cli/cmd/bookmarks/    add, get, list, export
```

**One program owns a database; the others go through its contract.** The worker and CLI know `bookmarkapi`, never the schema, so a migration can't break them.
[worker/cmd/worker/main.go:39](worker/cmd/worker/main.go#L39)
```go
bookmarks := bookmarkapi.NewClient(bookmarkapi.Options{BaseURL: cfg.APIURL})
```

**`main` is the blueprint of the program.** Read from top to bottom it says what the program is made of and what it offers: config, resources, how they fit together, the commands, run. Whatever does work lives in a package: `package main` declares no types and no methods, and parses no flags. Each package declares the options it takes, and `main` fills them in; a second file in `main` is only there to break up a `run` that grew too long.
[cli/cmd/bookmarks/main.go:23](cli/cmd/bookmarks/main.go#L23)
```go
client := bookmarkapi.NewClient(bookmarkapi.Options{BaseURL: os.Getenv("BOOKMARKS_API_URL")})
h := cli.NewHandler(apibookmarks.New(client), out)

program := cli.Program{
	Name:  "bookmarks",
	Notes: "Reads the API address from BOOKMARKS_API_URL (default http://localhost:8080).",
	Commands: []cli.Command{
		{Name: "add", Args: "<url>", Help: "save a page", Run: h.Add},
		{Name: "get", Args: "<id>", Help: "show one bookmark", Run: h.Get},
		{Name: "list", Args: "[-limit n]", Help: "show the newest bookmarks", Run: h.List},
		{Name: "export", Args: "<file>", Help: "write every bookmark to a new file", Run: h.Export},
	},
}
```

The CLI shows this rule. `api` and `worker` still keep their config in a file of its own, and `worker` its loop in `main`; don't copy that.

**The terminal belongs to `internal/cli`, as HTTP belongs to the package with the handlers.** It picks the command, splits and checks the arguments, prints, and sets the exit code. A command reads its input, makes one call and prints the answer, or writes it to the file it was given; what takes several calls or decides something is a service's work.
[cli/internal/cli/handler.go:57](cli/internal/cli/handler.go#L57)
```go
b, err := h.bookmarks.Get(ctx, id)
if err != nil {
	return fmt.Errorf("get %d: %w", id, err)
}
return printBookmark(h.out, b)
```

**Wire by hand in `main`: config → logger → resources → wire → run.**
[api/cmd/server/main.go:26](api/cmd/server/main.go#L26)
```go
func run() error {
	cfg, err := loadConfig()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return serve(ctx, cfg, log)
}
```

**Config from the environment, every problem reported at once.**
[api/cmd/server/config.go:42](api/cmd/server/config.go#L42)
```go
if cfg.MaxLimit, err = strconv.Atoi(env("BOOKMARKS_MAX_LIMIT", "100")); err != nil || cfg.MaxLimit <= 0 {
	errs = append(errs, fmt.Errorf("BOOKMARKS_MAX_LIMIT must be a positive integer, got %q", os.Getenv("BOOKMARKS_MAX_LIMIT")))
}

return cfg, errors.Join(errs...)
```

## Patterns

A pattern is a reusable answer to a problem that comes from the nature of the work, not from the business. Each has its own file in [guide](guide), found by its problem with [find-pattern.sh](scripts/find-pattern.sh) or in the [Problems](README.md#problems) table. It is written down as:

- **Problem**, told without naming a product, and what goes wrong when it is ignored.
- **Fits** when, and when it doesn't.
- **Solution**: the parts, and what must always hold.
- **Costs**: what you pay for it.

A pattern earns a place when the problem is really hard and the solution makes its callers simpler. How well proven it is, is its status. The code is an example for an API or a job that doesn't exist, with tests that cause the failure.

**A pattern is named after its solution and introduced by its problem.** The problem is what people look for; the solution is what they talk about afterwards.
```
httpclient/sessionresolver/   not tokenexpiry
```

**What never changes is shared code; what depends on the problem is injected.** Joining requests, replaying one and pacing them are the same everywhere. How to get a session and whether to repeat a request aren't.
[httpclient/sessionresolver/transport.go:25](httpclient/sessionresolver/transport.go#L25)
```go
type Resolver interface {
	Resolve(ctx context.Context, rejected string) (Session, error)
}
```

**Put a fact where everyone who needs it can reach it.** What's true of the API goes in its library; what's true of our system goes in the application. The pattern knows neither. When an integration departs from the pattern, the difference must trace back to one of the two. A quirk with a single caller may stay in the application until a second one needs it.
```
httpclient/remoteapi/              what kind each failure is; which responses refuse a session or ask to slow down; 10 requests a second
httpclient/internal/remoteclients/ where tokens are kept; how many of our processes share the limit; whether a request is repeated
```

## HTTP clients

[httpclient](httpclient) has one package per pattern. [remoteapi](httpclient/remoteapi) is the client of an imaginary API that uses them, and [remoteclients](httpclient/internal/remoteclients) the application that injects its own decisions:

[httpclient/internal/remoteclients/clients.go:56](httpclient/internal/remoteclients/clients.go#L56)
```go
session := sessionresolver.NewTransport(
	retrypolicy.NewTransport(c.paced, c.opts.Retry),
	sessionresolver.Share(user, resolveTimeout),
	sessionresolver.Options{Refused: remoteapi.Refused},
)
return remoteapi.NewClient(remoteapi.Options{BaseURL: c.opts.BaseURL, Transport: session})
```

The order matters. The pacer is innermost, so every try waits its turn; the session is outermost, so a refused token is replaced rather than retried.

## Temporal

[temporal](temporal) has one package per pattern for workflows: fanning out, stopping, cleaning up, resuming, waiting, running for a long time and keeping schedules up to date. [copying](temporal/internal/copying) is a small workflow that uses some of them.

- A workflow decides and activities do the I/O, so the workflow is tested without a server and the activities without a workflow.
- Inputs and results end up in the history, so pass references to files, never their contents.

**Activities state their full `RetryPolicy`.** The default retries forever.
[temporal/internal/copying/workflow.go:27](temporal/internal/copying/workflow.go#L27)
```go
RetryPolicy: &temporal.RetryPolicy{
	InitialInterval:    5 * time.Second,
	BackoffCoefficient: 2,
	MaximumInterval:    5 * time.Minute,
	MaximumAttempts:    5,
},
```

**Workflows and activities are registered and called by their function or method, never by a string.** The name in a trace is then the name in the code, the compiler catches a wrong one, and an editor finds every use. The name is also part of what is running: renaming the function is a change to running workflows, and the replay test shows it.
[temporal/internal/copying/schedules.go:119](temporal/internal/copying/schedules.go#L119)
```go
return &client.ScheduleWorkflowAction{
	ID:        WorkflowID(library),
	Workflow:  CopyWorkflow,
```
[temporal/internal/copying/replay_test.go:68](temporal/internal/copying/replay_test.go#L68)
```go
w.RegisterWorkflow(CopyWorkflow)
w.RegisterActivity(NewActivities(Deps{Storage: &BusyOnceStub{wait: tc.wait}, MinWait: time.Millisecond}))
```

**A workflow id says what may run only once.**
[temporal/internal/copying/copying.go:29](temporal/internal/copying/copying.go#L29)
```go
// WorkflowID allows one running copy per library.
func WorkflowID(library string) string {
	return fmt.Sprintf("library:%s:copy", library)
}
```

## Tests

**HTTP clients are tested against `httptest` servers.** What waits between requests is tested with a stub transport inside `synctest`, where a real connection would stop the fake clock.
[library/titlefetch/client_test.go:55](library/titlefetch/client_test.go#L55)
```go
srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
```

**Tests cover every way the code can fail, and every outcome a caller can reasonably expect.** A bug may come from unknown or unreasonable input or from a broken contract, never from a case we didn't cover. For every call that can fail, test that it does, and what is left behind: no half answer next to the error, nothing saved, nothing left open.
[api/pkg/bookmarkapi/client_test.go:301](api/pkg/bookmarkapi/client_test.go#L301)
```go
	name:          "answer of another shape - should not return the part that fits",
	baseURL:       malformed.URL,
	expectedError: "decode response: json: cannot unmarshal string into Go struct field Bookmark.id of type int64",
},
{
	name:          "answer cut short - should return the error",
	baseURL:       cutShort.URL,
```

- Walk through the code, not the feature: each returned error, each branch, each default, a caller that leaves, an answer that is cut short, empty and boundary values.
- Coverage finds what was forgotten; it doesn't prove the rest. A line that ran without an assertion on its outcome isn't tested.
- When a failure can't be caused, question the code first: the branch may not be needed, or what fails may have to be injected. If it has to stay, leave it untested and say so instead of faking it.
- A bug that gets through adds the case that would have caught it.

## SQL

**Hand-written SQL; every migration has a down.**
[api/internal/sqlstore/store.go:47](api/internal/sqlstore/store.go#L47)
```go
const q = `
	INSERT INTO bookmarks (url, title, title_fetched_at, created_at)
	VALUES (?, ?, ?, ?)
	ON CONFLICT (url) DO NOTHING
	RETURNING id`
```

**Migrations are embedded and tracked in `schema_migrations`.**
[api/internal/sqlstore/migrate.go:13](api/internal/sqlstore/migrate.go#L13)
```go
//go:embed migrations/*.sql
var migrations embed.FS
```

## Never

[gocheck](gocheck/check.go) reports each of these outside tests:

- `panic`: return an error.
- `init()`: nobody sees it run. Do the work in a constructor or in `main`.
- A package-level logger or clock: tests that run together would share it.

## Left out

- A logger in every type, `doc.go` files.
