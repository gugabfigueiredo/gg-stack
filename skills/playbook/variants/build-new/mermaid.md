---
name: build-new
description: Build something new from a request, in order — write down what counts as done, classify the problem and look up its pattern, settle every assumption about what we do not control, design, build and test each outcome, report. Each step names the evidence that ends it and when to stop and ask. Use when asked to write a new program, feature, client or job, and before writing its code. Not for a bug, or for a small change that needs no design.
---

# build-new

## Division of labor

```mermaid
flowchart LR
  L[who leads; small model: a script<br/>step 2: scripts/step.py classify] -->|record, never the conversation| W[worker, clean context, one step]
  W -->|delivers| K{check}
  K -->|passes| N[write record, next step]
  K -->|fails, under 3 tries: say which check failed| W
  K -->|fails 3 times| X([stop the chain, record where, go to step 6])
  W -->|same action 3 times, same result| X2[end the task] --> K
  W -->|memory had to be shortened| X3[task too big: cut it smaller] --> L
```

```mermaid
flowchart TD
  A1[1: request, documents] --> B1[Wanted, Done when numbered, Harm] --> C1{every number quotes the request?}
  A2[2: request, documents, list of problems] --> B2[pattern per problem, or uncovered] --> C2{quotes in the text?<br/>choice holds against the pattern's own page?}
  A3[3: Ask first, documents] --> B3[answer + source each, or open] --> C3{quotes in their source?}
  A4[4: patterns, answers, Done when] --> B4[parts, outcomes] --> C4{every Done when number has an outcome?}
  A5[5: one part, its outcomes, pattern's code, exact paths] --> B5[code + tests of that part] --> C5{compiles, tests pass, one per outcome?}
  A6[6: record] --> B6[report] --> C6{verdict follows from record?}
```

## Flow

```mermaid
flowchart TD
  START([request]) --> REC[open record: scratch file, outside repo]
  REC --> U1

  subgraph S1[1 UNDERSTAND]
    U1[read whole request, documents it names, code it touches] --> U2[write wanted, for whom, in own words]
    U2 --> U3[write done when, numbered: results somebody can see,<br/>also on failure, stop halfway, second run]
    U3 --> U4[write harm that can't be undone: money, messages, lost data]
    U4 --> U5{two readings lead to different programs?<br/>nobody could tell it is done?}
  end
  U5 -->|any yes| ASK1[/STOP, ASK/]
  U5 -->|no| E1[(record: Wanted, Done when, Harm)]
  E1 --> C1

  subgraph S2[2 CLASSIFY]
    C1[split into problems, one sentence each,<br/>without technology or use] --> C2[look each up: find-pattern.sh<br/>other language: how the repo solves it]
    C2 --> C3{Problem, Fits, Constraints match the case?}
    C3 -->|no| C4{needs a choice of pattern, architecture or failure handling?}
    C4 -->|no| C5[ordinary code]
    C4 -->|yes| C6[uncovered]
  end
  C6 --> ASK2[/STOP, ASK: one proposal + what would show it works/]
  ASK2 -->|answered| E2
  C3 -->|yes| E2[(record: each problem + pattern or uncovered)]
  C5 --> E2
  E2 --> Q1

  subgraph S3[3 SETTLE THE QUESTIONS]
    Q1[collect: patterns' Ask first + all else taken for granted<br/>about systems, data, rules not ours] --> Q0{business rule?}
    Q0 -->|no| Q2[look up: documentation, contract, other side's code] --> Q3{settled?}
    Q3 -->|no| Q4{trial can do no harm?}
    Q4 -->|yes| Q5[try it: shows what happened once, not what is promised] --> Q6{settled?}
    Q0 -->|yes| Q7
    Q4 -->|no| Q7[ask a person: one message, each with what depends on it]
    Q6 -->|no| Q7
    Q7 --> Q8{answered?}
    Q8 -->|no| Q9{one way does no harm under every answer?}
    Q9 -->|yes| Q10[take it]
    Q3 & Q6 & Q8 -->|yes| Q11{rules a pattern out?}
  end
  Q9 -->|no| ASK3[/STOP, ASK/]
  Q11 -->|yes| C1
  ASK3 -->|answered| Q11
  Q11 -->|no| E3[(record: question + answer + source, or open)]
  Q10 --> E3
  E3 --> D1

  subgraph S4[4 DESIGN]
    D1[name parts + pattern each follows, its code or shape] --> D2[work that outlives a run: states,<br/>what is saved before each call to another system]
    D2 --> D3[list outcomes: the patterns', each refusal, no answer,<br/>stop at any point, second run; each: what the program does]
    D3 --> D4{holds against Done when and Harm, number by number?}
    D4 -->|no| D1
    D4 -->|yes| D5{takes something new for granted?}
  end
  D5 -->|yes| Q1
  D5 -->|no| E4[(record: Design, Outcomes, no empty place)]
  E4 --> B1

  subgraph S5[5 BUILD AND TEST]
    B1[one part at a time + one test per outcome,<br/>from the record, not from the code; Go: load go-test] --> B2[stand-in behaves as recorded answers say,<br/>unpleasant ones included]
    B2 --> B3[part's tests, then full module tests] --> B4{pass?}
    B4 -->|no| B5{what is wrong?}
    B5 -->|code| B1
    B4 -->|yes| B6[git diff line by line: experiments out,<br/>nothing the record doesn't call for]
  end
  B5 -->|design| D1
  B5 -->|answer| Q1
  B6 --> E5[(record: passing test per outcome;<br/>can't be tested: Not checked + why)]
  E5 --> P2

  subgraph S6[6 REPORT]
    P2{first line: Verdict}
    P2 -->|each Done when number shown by a test or run,<br/>not just 'all tests pass'| P3([Done])
    P2 -->|something built, not every number shown| P4([Partly + what is missing, open question first])
    P5([Not done + the open question or the failed check])
    P1[design, answers + sources, open, not checked]
  end
  ASK1 -->|answered| U2
  ASK1 & ASK2 & ASK3 -.->|no answer| N1{something safe doesn't depend on it?}
  N1 -->|yes, build only that| D1
  N1 -->|no| P5
  P3 & P4 & P5 --> P1 --> P6[uncovered problem solved: stays in this repo,<br/>propose as trial pattern once it has worked]
  P6 -.->|only when asked| P7[pr skill]
```

## Never

```mermaid
flowchart LR
  N((never)) --- N1[write solution code before step 5]
  N --- N2[close a step on a guess; mark it guess]
  N --- N3[skip a step unrecorded: which + why]
  N --- N4[bend the case to fit a pattern]
  N --- N5[fill in an open question silently]
  N --- N6[weaken a test to get green]
```

## Record

```mermaid
classDiagram
  class Record {
    Wanted: what, for whom
    Done when: results somebody can see, failures included
    Harm: what can't be undone
    Problems: general sentence, pattern or uncovered + proposal + answer
    Questions: question, answer, source, or open + what depends on it
    Design: parts, pattern each follows
    Outcomes: outcome, what the program does, test, verdict
    Also ran: tests, verdict
    Not checked: assumptions
    Verdict: Done / Partly / Not done, what shows it
  }
```
