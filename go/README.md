# gg-stack/go

To solve a problem the way we do, look it up:

```sh
scripts/find-pattern.sh
```

It lists the kinds of problem, then the problems of the kinds you choose, then one pattern with its code. Nothing else has to be read.

[STYLE.md](STYLE.md) has the general rules, [guide](guide) one file per pattern, and [EXAMPLES.md](EXAMPLES.md) the code they quote and how to run it: a small bookmarks system split into one example per kind of program, and patterns in three modules: for any program, for clients of HTTP APIs and for Temporal. Each is its own Go module, so what one offers the others is really public.

## Problems

A trial has worked in one place, or is being tried out. If none of these is your problem, there is no pattern for it.

| Problem | Tags | Pattern |
|---|---|---|
| Long work forgets how far it got after a crash, or skips a piece it never finished | crash lost-or-twice takes-long | [Save progress after the work](guide/save-progress-after-the-work.md) |
| A queue that redelivers loses messages that failed, or brings one unreadable message back forever | lost-or-twice refused | [Acknowledge or redeliver](guide/acknowledge-or-redeliver.md) |
| We stop working whenever the source of our data is down, although old data would do no harm | source-fails out-of-date | [Last known value](guide/last-known-value.md) (trial) |
| Jobs that must hold their data in memory are small enough alone, and together they use it up | limit at-once | [Shared memory budget](guide/shared-memory-budget.md) (trial) |
| A command that stops halfway leaves things behind, or cleans up what wasn't its own | crash | [Check first, undo only your own](guide/check-first-undo-only-your-own.md) (trial) |
| An access token expires while many requests use it, or refreshing it twice locks us out | refused at-once out-of-date | [Session resolver](guide/session-resolver.md) |
| Every client keeps to the API's rate limit, and together they still go over it | limit at-once | [Shared pacer](guide/shared-pacer.md) |
| A list comes in pages, and half of it can pass for the whole, or the reading never ends | in-pieces | [Pages as a sequence](guide/pages-as-a-sequence.md) |
| A caller has to react to why an API refused, and only gets text | refused source-fails | [Failures by kind](guide/failures-by-kind.md) |
| "Too many requests" can mean slow down or come back tomorrow | limit refused | [Throttled or spent](guide/throttled-or-spent.md) |
| What a refusal means depends on the application, and the client decides it for all of them | refused | [Injected meaning](guide/injected-meaning.md) (trial) |
| A failure may pass if repeated, but the client doesn't know whether repeating is safe or wanted | source-fails lost-or-twice | [Injected retry](guide/injected-retry.md) (trial) |
| Another system answers "started" and has the result minutes or hours later | takes-long | [Remote job](guide/remote-job.md) |
| The answer to a request that starts expensive work gets lost, and trying again starts it twice | lost-or-twice source-fails crash | [Submit once](guide/submit-once.md) |
| We need more data than one export job may cover, and a failure halfway mustn't start the jobs again | takes-long in-pieces crash | [Export in windows](guide/export-in-windows.md) (trial) |
| An API gives only so many days of data per request, and we need a longer period | limit in-pieces | [Range in windows](guide/range-in-windows.md) |
| An API refuses a request because its answer would be too large | limit in-pieces refused | [Split what is too large](guide/split-what-is-too-large.md) |
| A batch is answered with success although some of its items were refused | refused in-pieces lost-or-twice | [Batch that fails in part](guide/batch-that-fails-in-part.md) |
| Temporal: a workflow runs many activities, and each result leads to more work | temporal at-once | [Fan-out on one selector](guide/fan-out-on-one-selector.md) |
| Temporal: one activity finds out that none of the others can succeed | temporal at-once source-fails | [Stop everything once](guide/stop-everything-once.md) |
| Temporal: a cancelled workflow has to give something back | temporal crash | [Cleanup that survives cancellation](guide/cleanup-that-survives-cancellation.md) |
| Temporal: an activity ends in a way we planned for, but as an error: its result is lost and it is retried | temporal refused lost-or-twice | [Expected outcomes are data](guide/expected-outcomes-are-data.md) |
| Temporal: a long activity starts from the beginning whenever its worker restarts | temporal crash takes-long | [Resume from the heartbeat](guide/resume-from-the-heartbeat.md) |
| Temporal: a workflow has to wait for minutes or hours, and an activity that sleeps holds a worker | temporal takes-long limit | [Wait in the workflow](guide/wait-in-the-workflow.md) (trial) |
| Temporal: a workflow runs for days and its history fills up | temporal takes-long limit | [Checkpoint, drain, continue as new](guide/checkpoint-drain-continue-as-new.md) (trial) |
| Temporal: schedules declared in the code drift from the ones on the server | temporal out-of-date | [Reconcile what is declared with what is live](guide/reconcile-what-is-declared-with-what-is-live.md) |
| Temporal: a deploy changes what a workflow decides, and the ones already running get stuck | temporal out-of-date | [Replay recorded histories](guide/replay-recorded-histories.md) |

## Tags

| Tag | Choose it when |
|---|---|
| source-fails | something we depend on is down, slow or fails |
| refused | another system or a check says no, or it is unclear why |
| limit | a limit is reached: requests, memory, size, time range |
| at-once | many things run or ask at the same time |
| lost-or-twice | work or data is lost, done twice, or comes back again and again |
| crash | a crash, restart, cancellation or early stop leaves work half done |
| takes-long | something takes minutes, hours or days |
| in-pieces | data comes in pieces, or has to be cut into pieces |
| out-of-date | a copy, token, setting or running program is behind what is true now |
| temporal | the code is a Temporal workflow or activity |
