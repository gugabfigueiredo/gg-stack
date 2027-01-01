---
name: bug-fix
description: Fix a bug from evidence, in order — reproduce it, find the cause by ruling out hypotheses, write the failing test, make the smallest fix, run the same reproduction again. Each step names the evidence that ends it and when to stop and ask. Use when something is broken, fails, crashes, hangs, returns the wrong result or regressed, and before editing code to fix it. Not for a new feature, or for a question that only needs an answer.
---

# bug-fix

## Flow

```mermaid
flowchart TD
  START([bug]) --> REC[open record: scratch file, outside repo]
  REC --> R1

  subgraph S1[1 REPRODUCE]
    R1[run reported command / endpoint / input / workflow] --> R2{symptom seen?}
    R2 -->|no| R3[reporter's exact input, version, config] --> R4{seen?}
    R4 -->|no| R5[tighten: load, less time, twice at once, empty value] --> R6{seen?}
    R6 -->|no| R7[temp log at suspect point, rerun] --> R8{seen?}
    R8 -->|no| R9{production records show it?}
  end
  R9 -->|no| ASK1[/STOP, ASK: what was tried + one thing needed/]
  R2 & R4 & R6 & R8 -->|yes| E1[(record: command + output, N of M runs if flaky)]
  R9 -->|yes| E1P[(record: query + output)]
  E1 & E1P --> C1

  subgraph S2[2 FIND CAUSE]
    C1[trace symptom back to first bad value, read that code] --> C2{worked before?}
    C2 -->|yes| C3[git log -p, or git bisect in separate worktree] --> C4
    C2 -->|no| C4[write 2+ hypotheses + expected observation, before looking]
    C4 --> C5[test the one ruling out most, one change at a time]
    C5 --> C6{result, recorded}
    C6 -->|ruled out| C7[revert its changes] --> C8{hypotheses left?}
    C8 -->|yes| C5
    C8 -->|no, under 3 ruled out| C4
    C6 -->|confirmed| C9{explains whole symptom + intermittence?<br/>toggles symptom on/off?<br/>next why leaves this code or hits a decision?}
    C9 -->|any no| C4
  end
  C8 -->|no, 3 in a row ruled out| ASK2[/STOP, ASK: show record/]
  C9 -->|all yes| E2[(record: file:line + mechanism)]
  E2 --> T0

  subgraph S3[3 FAILING TEST]
    T0{needs new infra or mostly tests mocks?}
    T0 -->|no| T1[test beside existing ones, Go: load go-test] --> T2{run before fix}
    T2 -->|passes| T3{which is wrong?}
    T3 -->|test| T1
    T2 -->|fails, other reason| T1
  end
  T3 -->|cause| C4
  T0 -->|yes| E3N[(record: why no test, step 1 command is the check)]
  T2 -->|fails for the cause| E3[(record: name + failing output)]
  E3 & E3N --> F0

  subgraph S4[4 FIX]
    F0{changes public contract, stored data, relied-on behaviour?<br/>existing test asserts the bug?}
    F0 -->|no| F1[least change, where bad state is made] --> F2[search same mistake elsewhere]
    F2 --> F3{same cause?}
    F3 -->|yes| F4[fix here]
    F3 -->|no| F5[report only]
  end
  F0 -->|yes| ASK3[/STOP, ASK/]
  F4 & F5 --> E4[(record: files, one clause each)]
  E4 --> V1

  subgraph S5[5 SAME CHECK AGAIN]
    V1[step 1 command, unchanged; flaky: enough runs for old rate to show several] --> V2{symptom gone?}
    V2 -->|yes| V3[step 3 test + full module tests] --> V4{pass?}
    V4 -->|yes| V5[git diff line by line: temp logs, experiments out]
    V2 -->|never reproduced| V3
    V2 -->|no / unclear| V6{evidence of two causes?}
    V6 -->|no| V7[revert fix]
    V6 -->|yes| V8[keep fix]
  end
  V7 & V8 --> V9{second failed fix in a row?}
  V4 -->|no| F0
  V9 -->|no| C4
  V9 -->|yes| V10[code back as before the first fix] --> V11[print values on the way to the failure, in test or code, run]
  V11 --> E6[(record: what both took for granted, cause or what the test does + a different cause + output showing it)] --> F0
  V5 --> E5[(record: outputs + not checked)]
  E5 --> P2

  subgraph S6[6 REPORT]
    P2{first line: Verdict}
    P2 -->|same check failed before, passes now,<br/>not just 'all tests pass'| P3([Done])
    P2 -->|fix in, symptom not shown to be gone| P4([Partly + what is missing])
    P5([Not done + what was ruled out, or the open question])
    P1[what was broken, cause, fix, before/after output, not checked]
  end
  ASK1 -->|answered| R1
  ASK2 -->|answered| C4
  ASK3 -->|answered| F1
  ASK1 & ASK2 & ASK3 -.->|no answer| P5
  ASK2 -.->|no answer, fix for one of two causes stays in| P4
  P3 & P4 & P5 --> P1 --> P6[propose a check that catches this mistake]
  P6 -.->|only when asked| P7[pr skill: Symptom = Case, before/after = artefact, production Target = query + quiet time]
```

## Never

```mermaid
flowchart LR
  N((never)) --- N1[edit suspect code before step 4]
  N --- N2[close a step on a guess; mark it guess]
  N --- N3[skip a step unrecorded: which + why]
  N --- N4[nil check / retry / longer timeout at the crash site as cause]
  N --- N5[weaken or delete a test to get green]
  N --- N6[ship 'might also help']
  N --- N7[no errors in log = success; first find a line proving it ran]
  N --- N8[unit test as repro, unless symptom is its return value]
```

## Production evidence

```mermaid
flowchart LR
  P((collect all)) --- A[first + last seen] --> A1[new? what was released?]
  P --- B[how often, out of how many] --> B1[everyone or one case?]
  P --- C[shared by failing, absent in working] --> C1[first split]
  P --- D[one failure end to end] --> D1[step where data turns bad]
  P --- E[same window before] --> E1[normal]
```

## Record

```mermaid
classDiagram
  class Record {
    Symptom: actual, expected, who, where
    Reproduce: command, output
    Hypotheses: cause, would show, open/ruled out/confirmed, evidence
    Cause: file:line, mechanism
    Test: name, failing output
    Fix: files, clause each
    Failed fixes: what they took for granted, different cause, output showing it
    Same check: command, output
    Also ran: tests, verdict
    Not checked: assumptions
    Verdict: Done / Partly / Not done, what shows it
  }
```
