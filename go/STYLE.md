# Style guide

How we write Go: patterns, architecture and handling failure. Each directory here is one example: `library`, `api`, `worker` and `cli` are named for the kind of program they show, `patterns` holds patterns tied to no technology, `httpclient` those for clients of HTTP APIs and `temporal` those for Temporal workflows. Rules quote them; [check-guide.sh](scripts/check-guide.sh) fails when a quote drifts from its source. Dependencies are out of scope: the rules hold with any logger, router, driver or test library.

*over* names what a rule beat where the code it came from disagreed.

## How it is enforced

- **A rule has an implementation here**: code it quotes, or a check that fails without it. A rule that has neither is missing its code, or it is too rigid and really a pattern for one problem. Add the code or change the rule.
- **Checks** cover what a script can decide: imports, quotes, migrations, what is never allowed.
- **Review** covers the rest, adversarially: compare new code with the closest code here and make every difference justify itself. Work out what the code is meant to accomplish first; a difference that serves its purpose stands.
- **A trial is an offer.** Review doesn't hold code to it, see Status below.
- **Line-level style has no rules.** Branches, naming details and layout are a judgement call; the code here is the reference.

## What a pattern is

A pattern is a complete solution for a problem that has been solved. It is written down after the solution delivered, and found again by its problem. When it stops solving the problem, it is changed.

- **The problem is general, the constraints make it specific.** Describe what goes wrong, without the technology or the use: a list in pages is the same problem from an API, a database or a file.
- **A constraint is a fact about the case at hand**: how another system answers, what does harm, a rule of the business. Once confirmed it is as hard as any other. Look it up or test it; ask a person for a rule of the business. The pattern names it, the project supplies it.
- **A constraint that changes the solution leads to a pattern that specializes this one.** One that changes a value is under "Yours to decide".
- **A pattern made of others points to them** and holds only what they can't know: their order, what passes between them, and what happens when one fails halfway.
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
- Only when you run where nobody can answer: follow the closest pattern and put the proposal in the final report.

## What stays out

gg-stack keeps the problem and its solution, never where they came from.

**Nobody can tell from gg-stack whose code taught it something.** [check-names.sh](scripts/check-names.sh) looks for private names in files, paths and commit messages. A script can't see the rest, so before anything comes in, ask:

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

**Wrap with `%w` and a short lowercase context.** *over* `"failed to x: %w"`, which repeats at every level
[api/internal/bookmark/service.go:78](api/internal/bookmark/service.go#L78)
```go
if err != nil {
	return Bookmark{}, fmt.Errorf("insert %s: %w", bm.URL, err)
}
```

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
	h.log.ErrorContext(r.Context(), "request failed", "method", r.Method, "path", r.URL.Path, "err", err)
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

**Except where credentials travel: there the error carries the status alone.** A token endpoint can echo what it was sent, and errors end up in logs.
[httpclient/remoteapi/client.go:103](httpclient/remoteapi/client.go#L103)
```go
case resp.StatusCode/100 != 2:
	// WHY: token endpoints can echo the credentials they were sent, and errors end up in logs.
	return Token{}, fmt.Errorf("remoteapi: exchange token: status %d", resp.StatusCode)
}
```

**An unexported helper's error may go up unwrapped when it already says what failed.**
[api/internal/bookmark/service.go:63](api/internal/bookmark/service.go#L63)
```go
u, err := parseURL(rawURL)
if err != nil {
	return Bookmark{}, err
}
```

**`_ =` discards only an error nobody can act on.** Here the status is already sent.
[api/internal/httpapi/handler.go:266](api/internal/httpapi/handler.go#L266)
```go
w.WriteHeader(status)
_ = json.NewEncoder(w).Encode(v)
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
	s.log.WarnContext(ctx, "title fetch deferred", "url", bm.URL, "err", err)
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

**Cancellation isn't an item's failure.** Check `ctx.Err()` before blaming the item, or a shutdown marks healthy work as failed.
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

**A failed close is a failed write.** The last bytes may only reach the disk on `Close`, so a writer returns its error. `defer Close()` is for what was only read.
[cli/cmd/bookmarks/main.go:135](cli/cmd/bookmarks/main.go#L135)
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

## Naming

**Sentinels are `ErrX`, unexported when only the package checks them.**
[api/internal/httpapi/handler.go:221](api/internal/httpapi/handler.go#L221)
```go
var (
	errBadRequest = errors.New("bad request")
	errTooLarge   = errors.New("body too large")
)
```

**Constructors lean on the package name: `sqlstore.Open`, not `sqlstore.NewSQLStore`.**
[api/internal/sqlstore/store.go:23](api/internal/sqlstore/store.go#L23)
```go
func Open(ctx context.Context, path string) (*Store, error) {
```

**A pattern is named after its solution and introduced by its problem.** The problem is what people look for; the solution is what they talk about afterwards.
```
httpclient/sessionresolver/   not tokenexpiry
```

## Logging

**A fixed lowercase message plus key/value pairs; keys in camelCase, the error under `err`.** *over* capitalised messages and `"error"`
[api/cmd/server/main.go:59](api/cmd/server/main.go#L59)
```go
log.InfoContext(ctx, "server listening", "addr", cfg.Addr, "dbPath", cfg.DBPath)
```

**JSON to stdout.**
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
[httpclient/apierror/apierror.go:67](httpclient/apierror/apierror.go#L67)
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

**Small interfaces, declared by the consumer, without an `I` prefix.** *over* provider-side `IStore`
[worker/internal/titles/titles.go:19](worker/internal/titles/titles.go#L19)
```go
type Bookmarks interface {
	ListUntitled(ctx context.Context, limit int) ([]bookmarkapi.Bookmark, error)
	SetTitle(ctx context.Context, id int64, title string) error
	DeferTitle(ctx context.Context, id int64, nextTry time.Time) error
}
```

**An adapter states at compile time which of our interfaces it implements.** A mismatch then shows up in the adapter, not wherever it is wired.
[api/internal/sqlstore/store.go:17](api/internal/sqlstore/store.go#L17)
```go
var _ bookmark.Store = (*Store)(nil)
```

**Share types by meaning, never by shape.** A wire response and a concept value stay separate even with matching fields; map at the boundary.
[api/internal/httpapi/handler.go:252](api/internal/httpapi/handler.go#L252)
```go
func toResponse(b bookmark.Bookmark) bookmarkapi.Bookmark {
	return bookmarkapi.Bookmark{ID: b.ID, URL: b.URL, Title: b.Title, TitleTries: b.TitleTries, CreatedAt: b.CreatedAt}
}
```

**`ctx` comes first on every call that does I/O, and outbound requests carry it.**
[api/internal/bookmark/service.go:62](api/internal/bookmark/service.go#L62)
```go
func (s *Service) Add(ctx context.Context, rawURL string) (Bookmark, error) {
```

**Type parameters are for code that carries the caller's type without looking into it.** *over* adapters and iterators only, which the patterns here outgrew.
[patterns/lastknown/lastknown.go:50](patterns/lastknown/lastknown.go#L50)
```go
func New[V any](fetch Fetch[V], opts Options) *Value[V] {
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
httpclient/sessionresolver/        pattern: keep a session working
httpclient/remoteapi/              library: one outside API
httpclient/internal/remoteclients/ assembly: that API, for our users
```

**An adapter exposes one IO frontier and decides nothing.** It knows its API or database: protocol, limits, errors. It selects what to expose; what a result means is the caller's decision. A page without a title is an empty title, not a failure.
[library/titlefetch/client.go:79](library/titlefetch/client.go#L79)
```go
m := titleTag.FindSubmatch(page)
if m == nil {
	return "", nil
}
```

**The client owns paging.** Callers range over items and never see a cursor. An error is the last value, and a cursor that stops advancing is one: otherwise the loop never ends. For APIs with cursors: [pages as a sequence](guide/pages-as-a-sequence.md).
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

**Imports follow the role.** A concept and a contract import nothing of ours; a service may import concepts and contracts; an adapter may import all of those and services, never another adapter. A pattern imports nothing of ours; a library may use patterns; an assembly joins both. Enforced by [check-imports.sh](scripts/check-imports.sh).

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

**Split files by concern, not one type per file.**
```
api/internal/bookmark/   bookmark.go  errors.go  service.go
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

**`defer Close()` right after a successful open, for what isn't being written.**
[api/cmd/server/main.go:40](api/cmd/server/main.go#L40)
```go
store, err := sqlstore.Open(ctx, cfg.DBPath)
if err != nil {
	return fmt.Errorf("open store: %w", err)
}
defer store.Close()
```

**Config from the environment, every problem reported at once.**
[api/cmd/server/config.go:42](api/cmd/server/config.go#L42)
```go
if cfg.MaxLimit, err = strconv.Atoi(env("BOOKMARKS_MAX_LIMIT", "100")); err != nil || cfg.MaxLimit <= 0 {
	errs = append(errs, fmt.Errorf("BOOKMARKS_MAX_LIMIT must be a positive integer, got %q", os.Getenv("BOOKMARKS_MAX_LIMIT")))
}

return cfg, errors.Join(errs...)
```

**`main` prints `name: msg` to stderr and picks the exit code.**
[cli/cmd/bookmarks/main.go:29](cli/cmd/bookmarks/main.go#L29)
```go
func main() {
	err := run(os.Args[1:], os.Stdout)
	switch {
	case err == nil:
	case errors.Is(err, errUsage):
		fmt.Fprintf(os.Stderr, "bookmarks: %v\n%s\n", err, usage)
		os.Exit(2)
	default:
		fmt.Fprintln(os.Stderr, "bookmarks:", err)
		os.Exit(1)
	}
}
```

## Patterns

A pattern is a reusable answer to a problem that comes from the nature of the work, not from the business. Each has its own file in [guide](guide), found by its problem with [find-pattern.sh](scripts/find-pattern.sh) or in the [Problems](README.md#problems) table. It is written down as:

- **Problem**, told without naming a product, and what goes wrong when it is ignored.
- **Fits** when, and when it doesn't.
- **Solution**: the parts, and what must always hold.
- **Costs**: what you pay for it.

A pattern earns a place when the problem is really hard and the solution makes its callers simpler. How well proven it is, is its status. The code is an example for an API or a job that doesn't exist, with tests that cause the failure.

**What never changes is shared code; what depends on the problem is injected.** Joining requests, replaying one and pacing them are the same everywhere. How to get a session, whether to repeat a request and what a refusal means aren't.
[httpclient/sessionresolver/transport.go:25](httpclient/sessionresolver/transport.go#L25)
```go
type Resolver interface {
	Resolve(ctx context.Context, rejected string) (Session, error)
}
```

**Put a fact where everyone who needs it can reach it.** What's true of the API goes in its library; what's true of our system goes in the application. The pattern knows neither. When an integration departs from the pattern, the difference must trace back to one of the two. A quirk with a single caller may stay in the application until a second one needs it.
```
httpclient/remoteapi/              which responses refuse a session or ask to slow down; 10 requests a second
httpclient/internal/remoteclients/ where tokens are kept; how many of our processes share the limit; what a refusal means to us
```

## HTTP clients

[httpclient](httpclient) has one package per pattern. [remoteapi](httpclient/remoteapi) is the client of an imaginary API that uses them, and [remoteclients](httpclient/internal/remoteclients) the application that injects its own decisions:

[httpclient/internal/remoteclients/clients.go:64](httpclient/internal/remoteclients/clients.go#L64)
```go
session := sessionresolver.NewTransport(
	retrypolicy.NewTransport(c.paced, c.opts.Retry),
	sessionresolver.Share(user, resolveTimeout),
	sessionresolver.Options{Refused: remoteapi.Refused},
)
return remoteapi.NewClient(remoteapi.Options{
	BaseURL:   c.opts.BaseURL,
	Transport: session,
	Classify:  meaningForUs,
})
```

The order matters. The pacer is innermost, so every try waits its turn; the session is outermost, so a refused token is replaced rather than retried.

## Temporal

[temporal](temporal) has one package per pattern for workflows: fanning out, stopping, cleaning up, resuming, waiting, running for a long time and keeping schedules up to date. [copying](temporal/internal/copying) is a small workflow that uses some of them.

- A workflow decides and activities do the I/O, so the workflow is tested without a server and the activities without a workflow.
- Inputs and results end up in the history, so pass references to files, never their contents.

**Workflows are package-level funcs, `XWorkflow(ctx, XInput) (XOutput, error)`.**
[temporal/internal/copying/workflow.go:36](temporal/internal/copying/workflow.go#L36)
```go
func CopyWorkflow(ctx workflow.Context, input CopyInput) (CopyOutput, error) {
```

**Activities are methods on a struct, referenced through a nil-valued var.**
[temporal/internal/copying/workflow.go:50](temporal/internal/copying/workflow.go#L50)
```go
var a *Activities
return workflow.ExecuteActivity(ctx, a.CopyFiles, CopyFilesInput{Folder: folder.Name, After: folder.Progress})
```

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

**Table-driven; expected errors are `error` values, checked with `EqualError` when set and `NoError` otherwise.** *over* `assert.Equal` on errors, which compares how an error was built
[api/internal/bookmark/service_test.go:99](api/internal/bookmark/service_test.go#L99)
```go
b := NewService(tc.store, tc.fetcher, log, Options{Now: func() time.Time { return fixedNow }})
output, err := b.Add(context.Background(), tc.rawURL)
if tc.expectedError != nil {
	assert.EqualError(t, err, tc.expectedError.Error())
} else {
	assert.NoError(t, err)
}
```

**An error whose fields the caller reads is compared whole.** Its text leaves out the wait, so `EqualError` would miss a wrong one.
[library/titlefetch/client_test.go:124](library/titlefetch/client_test.go#L124)
```go
_, err := NewClient(Options{Now: func() time.Time { return now }}).Title(context.Background(), srv.URL)
assert.Equal(t, tc.expectedError, err)
```

**Stubs are hand-written: they embed the interface, return what the case sets and record the calls it checks.**
[api/internal/bookmark/service_test.go:347](api/internal/bookmark/service_test.go#L347)
```go
type StoreStub struct {
	Store

	InsertCalledWith Bookmark
	InsertOutput     int64
	InsertError      error
```

**HTTP clients are tested against `httptest` servers.** What waits between requests is tested with a stub transport inside `synctest`, where a real connection would stop the fake clock.
[library/titlefetch/client_test.go:55](library/titlefetch/client_test.go#L55)
```go
srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
```

**Tests cover every way the code can fail, and every outcome a caller can reasonably expect.** A bug may come from unknown or unreasonable input or from a broken contract, never from a case we didn't cover. For every call that can fail, test that it does, and what is left behind: no half answer next to the error, nothing saved, nothing left open.
[api/pkg/bookmarkapi/client_test.go:300](api/pkg/bookmarkapi/client_test.go#L300)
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

## SQL and shell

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

**Bash with `set -euo pipefail` and a `usage()`.**
[scripts/smoke.sh:1](scripts/smoke.sh#L1)
```bash
#!/usr/bin/env bash
set -euo pipefail

usage() {
```

## Never

[check-never.sh](scripts/check-never.sh) fails on each of these outside tests:

- `panic`: return an error.
- `init()`: nobody sees it run. Do the work in a constructor or in `main`.
- A package-level logger or clock: tests that run together would share it.

## Commits

**Conventional Commits, the subject stating the effect.**
```
feat(go): make the queue, paging and shutdown survive failure
```

## Left out

- A logger in every type, `doc.go` files.
