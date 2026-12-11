# Spec grammar: testable requirements, checked by native re-read

> Applies when: writing or reviewing behavioral requirements and acceptance criteria.

Acceptance criteria are the contract the seal checks ([`testing.md`](testing.md), [`code-review.md`](code-review.md)). Prose criteria can't falsify ambiguity ("handle errors gracefully") — it slips every gate. This adds an **optional, recommended structure** making behavioral requirements testable by construction; the root re-reads the spec before `/rite-define` plans against a malformed requirement. Grammar counterpart to testing: testing proves behavior; this writes each behavior so it can be proven.
## Progressive rigor: when to use the structured form

Match rigor to stakes:

- **Routine change:** flat checklist form stays — one bullet per criterion, tagged `AC-###`:
  ```markdown
  ## Acceptance criteria
  - [ ] AC-001: export returns a CSV with a header row
  - [ ] AC-002: an empty dataset returns 204, not an empty 200
  ```
- **High-risk requirement** (auth, data model, state machine, public API, money, migration): use the structured **Requirement / Scenario** grammar below — writing WHEN/THEN forces edge cases out at spec time.

A spec mixes both. **Absence of structured requirements is never a failure** (nothing to inspect on flat bullets, same as the principles gate).

## The structured form

```markdown
### Requirement: Session tokens expire after inactivity
The system SHALL reject any session token older than 15 minutes of inactivity.

#### Scenario: token past the inactivity window
- [ ] AC-004: **WHEN** a request presents a token whose last use was > 15m ago
            **THEN** the request is rejected with 401 and the token is revoked

#### Scenario: token within the window
- [ ] AC-005: **WHEN** a request presents a token last used < 15m ago
            **THEN** the request is served and the last-use timestamp advances
```

The normative rules the root checks:

- **`### Requirement: <name>`:** a level-3 heading. Its block MUST carry a **SHALL** or
  **MUST** statement (in the header or the body) describing the core behavior. Keep the name
  descriptive and under ~50 characters.
- **Header identity:** names are unique per spec (matching is by header text); renaming = remove + add.
- **Scenario ownership:** every `### Requirement:` owns ≥1 `#### Scenario:`; none = an assertion no test targets.
- **WHEN/THEN:** trigger + observable outcome (AND chains extra conditions); uppercase keywords; either half missing isn't falsifiable.
- **EARS (optional):** for state and error, the five standard clauses are also valid and recommended. Existing WHEN/THEN scenario lines stay valid; a spec may mix both.

  | Kind | Form |
  | --- | --- |
  | Ubiquitous | The system SHALL \<behavior> |
  | Event-driven | WHEN \<trigger> the system SHALL \<behavior> |
  | State-driven | WHILE \<in state> the system SHALL \<behavior> |
  | Unwanted | IF \<unwanted> THEN the system SHALL \<response> |
  | Optional | WHERE \<feature on> the system SHALL \<behavior> |

## State transitions (when behavior is stateful)

A requirement over a lifecycle (order, token, job, subscription, document) names its
states explicitly; prose verbs ("cancelled", "expired") scattered through scenarios are
not a state model. Add one transition table under the requirement:

| From | Event + guard | To | Observable effect |
|---|---|---|---|
| paid | refund recorded | refunded | balance restored; invoice re-openable |

- Enumerate states from the branches the current code/design already has first; a state
  no code path can reach is a **missing-state finding** to resolve in spec, not a state
  to design into existence silently.
- Name the invalid transitions: every `From × Event` pair the table omits must be
  either impossible by construction (say why) or carry a rejection scenario
  (`WHEN <event> in <state> THEN <denied, state unchanged>`).
- Terminal states name their exits (none, or the explicit re-entry event); a state
  entered with no exit and no terminal marking is an ambiguity, returned to clarify.
- **Failing case:** spec scenarios describe "cancel" from `pending` and `paid` but never
  from `shipped`; build invents an outcome (silent success, double refund, or 500) and
  proof passes because no scenario covers the omitted cell.

## Behavior first: WHAT, not HOW

A spec requirement describes observable behavior, not the implementation that delivers it
(the spec stays technology-agnostic: see [`spec-template.md`](../../../rite-spec/reference/spec-template.md)). "**THEN**
respond 401" is behavior; "**THEN** call `AuthGuard.reject()`" leaks the design and locks the
plan before `/rite-define` has chosen it. Name the input, the observable output, and the state
change, not the function, class, or library. Implementation belongs in `plan.md`, not the
requirement.

Acceptance criteria are **surface-anchored**: they observe the outermost surface the user or
system can see. If the feature is an API contract, the THEN names the response shape/status; if it
is a UI flow, the THEN names the visible state. Internal rows, helper calls, and emitted logs can
support proof, but they are not the criterion unless the spec's surface is explicitly internal.

## Unresolved-question marker (fail closed, never invent)

A requirement whose material answer is not yet known carries one marker line under a
`## Open questions` heading in `spec.md` — never inside an AC or Requirement line:

`- [UNRESOLVED: <qid> <one-line question>]`

- `<qid>` MUST name a live entry in `questions.md` or an `open` row in
  `decision-coverage.md` with a named owner. A marker with no backing entry is
  decoration and fails spec review.
- While any marker is open: `rite-clarify` MUST NOT write `Decision coverage: CLEAR`,
  temper/define MUST treat the marked behavior as an assumption with a named
  consequence or stop, and build MUST NOT implement the marked behavior. **Failing
  case:** a retention period left blank in spec is invented by build as 30 days and
  sealed as if specified.
- Closing a marker requires the answer recorded in `decisions.md` (or the owning
  artifact) and the marker removed in the same change; history lives in
  `questions.md`, not in a stale marker. A marker inside an AC line is malformed —
  grammar failure, returned to spec owner, never silently stripped downstream.

## How it composes (no new gate, no duplication)

- **`AC-###` ids nest inside scenarios.** Same ids as the flat form. Proof maps
  observed evidence; spec review checks meaning. Native re-read checks shape only.
- **Prove/Review hooks.** Each scenario is one behavior: WHEN/THEN or EARS maps
  to arrange/assert ([`testing.md`](testing.md)).
- **Checklists still apply.** Structure does not excuse a vague THEN.

## Outcome metrics are not acceptance criteria

A **buildable** acceptance criterion names an observable behavior a slice delivers and a test
proves. An **outcome metric** names a post-launch business result. The distinction decides
what the coverage gate may check.

Tag only buildable criteria with an `AC-###` id. An outcome metric carries no id and lives under
a separate **`## Success metrics`** heading:

```markdown
## Acceptance criteria
- [ ] AC-001: export returns a CSV with a header row      # buildable — a slice + a test

## Success metrics                                        # outcome — no AC id, not slice-mapped
- Support tickets about export drop by half within a quarter
```

Load-bearing test: **can one slice make this true and one test show it?** If no, it is a
success metric, not an acceptance criterion. Native traceability reviews map only
buildable `AC-###` IDs.

## Capability-impact declaration

Every new or materially revised feature spec contains exactly one concise standalone statement:

```text
Capability impact: <affected capability or capabilities and the observable change>
```

When no capability contract changes, use:

```text
Capability impact: none — <specific justification>
```

The statement scopes ledger inspection; it does not replace the capability suffix on a
delta heading. A vague list or an unjustified `none` blocks spec readiness.

## Native grammar re-read checklist

At the spec readiness gate, the controlling root re-opens `spec.md` and checks
each item against the file's exact headings and text. **No parser or replacement script** is introduced.

- [ ] `## Acceptance criteria` exists and every buildable criterion has one
  unique `AC-###` ID; success metrics have none.
- [ ] Every `### Requirement:` header is non-empty, unique, descriptive, and
  under ~50 characters.
- [ ] Every structured requirement contains a normative `SHALL` or `MUST`
  statement and at least one `#### Scenario:`.
- [ ] Scenario names are unique within their requirement; every scenario has an
  observable trigger/outcome (WHEN/THEN or EARS WHILE/IF), plus an `AC-###`
  criterion; it describes behavior rather than implementation.
- [ ] Delta headings use only ADDED, MODIFIED, or REMOVED; every delta section
  names at least one `### Requirement:` block, and no structured requirement
  sits outside a delta H2 when delta sections exist. Each named capability
  is contained under `.devrites/specs/`, and MODIFIED/REMOVED headers match the
  current ledger exactly. A near-match (case, whitespace, or word drift) is a
  typo to fix in the spec — never a rename-by-append.
- [ ] Exactly one capability-impact declaration exists and agrees with the ledger
  deltas, or gives a specific `none` justification.
- [ ] Every requirement admits one reading — the two-engineers test: if two
  competent engineers could implement the clause differently and both claim
  compliance, it is ambiguous; sharpen it into a scenario or split it.
- [ ] Re-read the entire requirements and acceptance sections once more after
  corrections so duplicates and partial edits cannot hide between blocks.

Any miss blocks spec readiness. Correct the spec; never soften or skip the
checklist. A flat-only spec still checks the acceptance section and has no
Requirement/Scenario rows to inspect.

## Delta form: when the capability ledger already holds this behavior

The Requirement / Scenario block is the unit the **capability ledger** stores: the living
`.devrites/specs/<capability>/spec.md` record of *what the system does now*, folded during
Polish before Review
([ledger reference](../../../rite-polish/reference/ledger.md)). When a feature changes behavior a
ledger already describes, write its spec as **deltas against the ledger** instead of a flat
snapshot, so the change (not merely the end state) is explicit and the fold is unambiguous.

Group the structured `### Requirement:` blocks under three H2 sections, each tagged with the
capability it folds into. One feature spec MAY carry deltas across several capabilities:

```markdown
## ADDED Requirements — capability: theming
### Requirement: Dark mode honors the system preference
The system SHALL default to the OS colour-scheme on first load.
#### Scenario: no stored preference
- [ ] AC-010: **WHEN** a first-time visitor loads the app **THEN** the theme matches the OS setting

## MODIFIED Requirements — capability: settings-ui
### Requirement: Settings exposes a theme control
<the full new version of the requirement — not just the diff>

## REMOVED Requirements — capability: theming
### Requirement: Theme is hard-coded to light
Removed — superseded by system-preference detection.
```

A **REMOVED** block is header plus removal rationale only — it carries no
`#### Scenario:` blocks; deleted scenarios never fold anywhere.

The Polish fold (`/rite-polish`) previews and writes through the host
filesystem. **ADDED** appends, **MODIFIED** replaces the same-named requirement, and
**REMOVED** deletes it. Matching is by **header identity** (the rule
above: names are unique and a rename is a remove + add), so the section MUST use the exact ledger
header text for MODIFIED / REMOVED.

For **MODIFIED**, compare the complete current requirement block with the proposed full
replacement under the lossless rule in [`ledger.md`](../../../rite-polish/reference/ledger.md). An unexplained
omission blocks readiness; it is not cleanup.

- **The `— capability: <name>` suffix is the fold target.** Omit it and the fold defaults to the
  feature slug: correct for a single-capability feature; name it explicitly when a feature spans
  more than one, or when the capability differs from the slug.
- **Pick the kind against the current ledger, not from memory.** Read the affected
  `.devrites/specs/<capability>/spec.md` directly. A real change marked ADDED yields two
  competing requirements; new behavior marked MODIFIED has nothing to replace.
- **Greenfield stays flat.** A capability with no ledger entry is all-new: write plain
  `### Requirement:` blocks with no delta H2; the first confirmed native ledger update seeds the capability as if
  every block were ADDED. Never pay delta ceremony for behavior that has no prior record.

At the spec gate, apply the native grammar re-read checklist above to the
feature spec, then rehearse the fold against the current ledger before readiness:
each **MODIFIED** and **REMOVED** header must exist verbatim in the current
ledger, and each **ADDED** header must be absent from it. Any grammar or delta
mismatch blocks readiness — a delta that would fail the Polish fold is a spec
defect, not a polish-time discovery. **Failing case:** a MODIFIED block renaming
its requirement passes review, then the fold deletes nothing and appends a
duplicate after implementation has already shipped.


## Unresolved-question markers (fail closed)

- `spec.md` may mark an unknown in place as `` `[NEEDS DECISION: q-YYYY-MM-DD-NNN]` `` beside the affected requirement/criterion; released workspaces use their recorded `Q-###` form. A free-text `` `[NEEDS CLARIFICATION: <question>]` `` placeholder is the drafting form from the spec template; it converts to the id-bound marker before readiness.
- The id must exist in `questions.md`, status open, with a `gate:` naming the resolving phase. Spec readiness treats any surviving marker as an open-question blocker (fail closed).
- Resolution removes the marker in the same edit that records the answer; markers pointing at resolved/dropped ids block too.
- Markers are forbidden in plan-stage artifacts and inside acceptance-criteria rows — unresolved criteria get reclassified or removed, not fenced.
- **Marker sweep (recorded, never by eye).** At spec readiness, Define entry, and Vet READY, run over the existing `spec.md`, `plan.md`, `tasks.md`, `test-plan.md`, `gates.md`:
  `grep -nE '\[NEEDS |(^|[^[:alnum:]_])(TBD|TODO|TBA)([^[:alnum:]_]|$)|\?\?\?|:[[:space:]]*<[^>]*>[[:space:]]*$'`.
  Only the bracketed form matches, so verdict lines (`Implementation readiness: NEEDS CLARIFICATION`) never hit. Discard, with reason, only hits inside fenced/inline code or on a line negating the token ("no TBD remains"). Record `marker sweep: <n> files, <k> hits, <d> discarded` with the gate's own record (`state.md` `spec_gate`, Define digest, `eng-review.md`); zero files is FAIL. A kept hit blocks that gate: an id-bound marker in `spec.md`, any hit in a plan-stage artifact, any bare placeholder or unfilled `<…>` field value. Product-code markers stay with `windows.md`. **Failing case:** `Retention: TBD` carries no marker and passes Spec and Define; a slice keeps `Tests/proof: <exact command + cwd …>` and Vet goes READY.
