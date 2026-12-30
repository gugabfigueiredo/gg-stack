# Canonical SKILL.md template

Every new-skill proposal emitted by `draft-proposal.sh` slot-fills this
template. The skill's own SKILL.md uses it too.

The `## Automation Strategy` section is **mandatory**. If the cluster signal
doesn't fill it, the placeholder `TODO: fill in` stays — the absence must be
visible.

```yaml
---
name: <slug>
description: >-
  Triggered when <human-readable signal>. <One-sentence summary of what the
  skill does.>
compatibility: claude-code >=1.0.0
allowed-tools: [<tool1>, <tool2>, ...]
metadata:
  version: 1.0.0
  author: <author>
---

# <Skill Title>

## Overview

<One paragraph: what this skill does and when it fires.>

## Automation Strategy

- **Scripts (deterministic):** <which steps run in shell — explicit list>
- **Inference (decision-making only):** <which steps delegate to the LLM, and
  why language understanding is genuinely required>
- **Batched LLM calls:** <if multiple judgments needed, one call with array
  output — never N separate calls>

## Prerequisites

- <required state, env, files>

## Workflow Steps

1. **<Step>**: <imperative>
2. **<Step>**: <imperative>

## Edge Cases & Pitfalls

- **<Case>**: <handling>

## Verification Requirements

- <success criterion>
```

## Slot variables

`draft-proposal.sh` substitutes these tokens when emitting a proposal:

| Token | Source |
|---|---|
| `<slug>` | `classify-cluster.sh` → `suggested_name` |
| `<Skill Title>` | titlecased `<slug>` |
| `<human-readable signal>` | cluster pattern + tool name |
| `<One-sentence summary…>` | derived from cluster `variants` |
| `<tool1>, <tool2>` | cluster tool list |
| `<Overview paragraph>` | template-filled from cluster shape |
| Automation Strategy contents | populated from cluster signal or `TODO: fill in` |
| `<required state, env, files>` | helper-import scan in target repo |
| Workflow Steps | derived from variants axis |
| Edge Cases | known pitfalls in target repo conventions |
| Verification Requirements | derived from cluster success criteria |
