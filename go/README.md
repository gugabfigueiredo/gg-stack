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
| We change our data and must tell another system, and a crash in between leaves one without the other | crash lost-or-twice | [Save the change with what it owes](guide/save-the-change-with-what-it-owes.md) (trial) |
| The same message or request arrives twice, and doing its work again does harm | lost-or-twice at-once crash | [Take in once](guide/take-in-once.md) (trial) |
| Two programs read the same data, both decide, and both write: the last one is given away twice, or newer data is overwritten | at-once lost-or-twice out-of-date | [Decide in the store](guide/decide-in-the-store.md) (trial) |
| Long work forgets how far it got after a crash, or skips a piece it never finished | crash lost-or-twice takes-long | [Save progress after the work](guide/save-progress-after-the-work.md) |
| A regular import of what is new or changed misses what shows up late or is corrected afterwards, without an error | out-of-date lost-or-twice | [Read what changed since last time](guide/read-what-changed-since-last-time.md) (trial) |
| A queue that redelivers loses messages that failed, or brings one unreadable message back forever | lost-or-twice refused | [Acknowledge or redeliver](guide/acknowledge-or-redeliver.md) |
| We stop working whenever the source of our data is down, although old data would do no harm | source-fails out-of-date | [Last known value](guide/last-known-value.md) (trial) |
| Jobs that must hold their data in memory are small enough alone, and together they use it up | limit at-once | [Shared memory budget](guide/shared-memory-budget.md) (trial) |
| A command that stops halfway leaves things behind, or cleans up what wasn't its own | crash | [Check first, undo only your own](guide/check-first-undo-only-your-own.md) (trial) |
| An access token expires while many requests use it, or refreshing it twice locks us out | refused at-once out-of-date | [Session resolver](guide/session-resolver.md) |
| Every client keeps to the API's rate limit, and together they still go over it | limit at-once | [Shared pacer](guide/shared-pacer.md) |
| A list comes in pages, and half of it can pass for the whole, or the reading never ends | in-pieces | [Pages as a sequence](guide/pages-as-a-sequence.md) |
| Every API fails in its own way, and whoever calls it only gets text or a status | refused source-fails | [Failures by kind](guide/failures-by-kind.md) |
| "Too many requests" can mean slow down or come back tomorrow | limit refused | [Throttled or spent](guide/throttled-or-spent.md) |
| A client makes a second call on its own, such as renewing a login, and its failure passes for an answer to the first | refused source-fails | [Call within a call](guide/call-within-a-call.md) (trial) |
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
| Temporal: an activity ends in a way we planned for, but as an error: its result is lost and it is retried | temporal refused | [Expected outcomes are data](guide/expected-outcomes-are-data.md) |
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

## Pattern tags

Classifying tags map everyday symptoms to patterns for weighted fuzzy search (`scripts/find-pattern.sh --search <term>...`). Identity tags separate neighbors that share the same classifying tags.

| Pattern | Classifying tags | Identity |
|---|---|---|
| save-the-change-with-what-it-owes | outbox transactional-outbox dual-write event-publishing notify webhook message-lost | side-effect:tell-after-commit |
| take-in-once | idempotent-receiver inbox deduplication duplicate-message repeated-webhook idempotency-key exactly-once | side-effect:receive-once |
| decide-in-the-store | race-condition lost-update optimistic-locking compare-and-swap version etag overselling lease claim lock unique-constraint | side-effect:conditional-write |
| save-progress-after-the-work | checkpoint cursor resume bookmark crash-recovery sync | scope:cursor-loop |
| read-what-changed-since-last-time | incremental-sync watermark high-water-mark updated-since modified-since delta late-arriving import missing-records | scope:changed-since |
| acknowledge-or-redeliver | queue ack nack dlq poison-message redelivery consumer | scope:message-queue |
| last-known-value | cache stale fallback degraded availability outage | freshness:stale-ok |
| shared-memory-budget | memory oom semaphore bytes concurrent-jobs allocation | limit:memory-budget |
| check-first-undo-only-your-own | cleanup rollback partial-state idempotent-setup temp-files | scope:local-undo |
| session-resolver | auth token 401 expiry refresh singleflight login | auth:token-refresh |
| shared-pacer | rate-limit throttle 429 pacing shared-client concurrency | limit:shared-rate |
| pages-as-a-sequence | pagination cursor iterator next-page stalled-page list | paging:cursor-seq |
| failures-by-kind | error-classification error-mapping sentinel http-status status-code api-error client-errors transport timeout no-answer | errors:typed-kind |
| throttled-or-spent | 429 retry-after quota rate-limit backoff budget-exhausted | limit:rate-vs-quota |
| call-within-a-call | nested-call inner-call composition token-refresh error-mapping misleading-error | errors:inner-call |
| injected-retry | retry backoff transient-error 503 timeout http-client | side-effect:safe-to-repeat |
| remote-job | async-job polling long-running status-check job-id | side-effect:async-poll |
| submit-once | idempotency idempotency-key duplicate double-charge 504 timeout lost-answer | side-effect:irreversible |
| export-in-windows | export time-range date-chunks async-job resume-export | window:async-job |
| range-in-windows | date-range time-window chunking period api-window | window:sync-query |
| split-what-is-too-large | 413 payload-too-large response-size bisect subdivide | failure:response-size |
| batch-that-fails-in-part | bulk partial-failure batch-items mixed-status 207 | failure:per-item |
| fan-out-on-one-selector | temporal fan-out selector concurrent-activities dynamic-work | temporal:fan-out |
| stop-everything-once | temporal cancel-all fail-fast abort-siblings | temporal:fail-fast |
| cleanup-that-survives-cancellation | temporal disconnected-context cleanup compensation cancel | temporal:cleanup |
| expected-outcomes-are-data | temporal non-retryable business-outcome activity-result | temporal:data-outcome |
| resume-from-the-heartbeat | temporal heartbeat long-activity worker-restart progress | temporal:heartbeat |
| wait-in-the-workflow | temporal timer sleep durable-wait delay | temporal:timer-wait |
| checkpoint-drain-continue-as-new | temporal continue-as-new history-limit long-running-workflow | temporal:continue-as-new |
| reconcile-what-is-declared-with-what-is-live | temporal schedule drift reconcile declarative | temporal:reconcile |
| replay-recorded-histories | temporal replay determinism versioning workflow-history | temporal:replay |
