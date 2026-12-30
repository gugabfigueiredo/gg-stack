# `extend-existing` proposal template

When `check-overlap.sh` finds an existing artifact that covers part of the
cluster's surface, `draft-proposal.sh` emits an extension proposal instead of
a new artifact. This is the canonical shape.

```markdown
# Extend existing artifact: `<target_path>`

**Why:** <cluster_count> recent invocations match the surface already covered
by `<existing_name>` but exercise <extension_kind>.

**Extension kind:** `<extension_kind>` — one of:
- `add-parameter` — same script, new `--flag` for an observed variant.
- `add-subcommand` — same script, new subcommand for a related verb.
- `add-section` — same skill, new workflow step or edge case.

**Anchor:** `<!-- notice-repetition: extend here -->`
(line `<line_number>` in `<target_path>`)

**Diff plan:**
- Append <N> new <variant|subcommand|section> entries.
- Add to `--help` block.
- Bump `metadata.version` if extending a skill.

**Observed variants triggering the extension:**
- `<variant-1>` (`<count>` invocations)
- `<variant-2>` (`<count>` invocations)
- ...

**Test plan:**
- Re-run each variant through the extended <script|skill>.
- Existing behavior unchanged for inputs already covered.
```

## Anchor discipline

Every script and skill emitted by this framework contains the literal comment
`<!-- notice-repetition: extend here -->`. `apply-proposal.sh` greps for it
when applying an extension. If the anchor is missing in the target, the
proposal falls back to `new-*` and notes the missing anchor.

## When `extension_kind` is ambiguous

If overlap is mid-confidence and the extension kind isn't obvious from the
cluster shape, mark `extension_kind: TBD` and let the user choose at approval
time. The skill body asks one question, then re-runs with the chosen kind.
