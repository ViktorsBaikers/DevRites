# Skill authoring

> Applies when: creating or editing skills, agents, hooks, or standards.

> **Source-checkout only:** where `pack/.claude/` exists, edit canonical source; run
> `bash scripts/build-host-artifacts.sh`, then validate. Installed generated mirrors are not authoring surfaces.

## Surface lifecycle

- **Promoted:** validated in `pack/`, `docs/skills.md`, `docs/command-map.md`.
- **Draft:** local, outside `pack/`.
- **Deprecated:** bridge with replacement/removal note.
- **Research:** `docs/research/`, never installed.

## Routing metadata

Description routes; it is not documentation.

- **Model-invoked:** omit `disable-model-invocation`; use a trigger-bearing
  description.
- **Explicit-only:** set `disable-model-invocation: true`, use a human summary,
  expose through `/rite`; generate Codex
  `policy.allow_implicit_invocation: false` without a stub description.
- Caps: public model-invoked 90 words; internal 75; explicit-only
  30; `devrites-lib` 60. Agent descriptions: 45 words.
- Model-visible `name` + `description` ≤5,200 routing characters;
  `explicit-only` and bodies/references do not count.
- Front-load one stable prompt/docs trigger. Allow at most one `Use when` and one `Not for` branch;
  move other detail into the body.
- State the nearest sibling's **defining constraint** (Seal decides; Ship mutates
  Git). Routing evals test it.
- A routing/tie-breaker change cites the mis-route it fixes and passes trigger corpora; no failing case, no change.
- Descriptions stay **mutually exclusive** across the pack: two skills claiming one trigger
  phrase is a routing defect fixed in the same change; rising wrong-skill fires signal a
  rotted trigger.
- Put examples/edges/rationale/procedure in body/reference—not frontmatter.

### Activation order

Owned by [`intent-map.md`](skill://devrites-lib/reference/intent-map.md#routing-order) § Routing order (tie ⇒ ask
once, never run two); authority conflicts follow [`core.md` § Precedence](core.md#precedence).
A wrong-skill fire is evidence for a routing change, not a prompt retry. **Failing
case:** `/rite-spec` fires on "review the security fix in this PR" and the turn
continues without recording the mis-route. Optional flags obey `core.md` rule 10.

## Body and placement

- Ordered steps end in checkable criteria.
- Declared steps are documented steps: any summary, output template, or eval that
  names "Step N" must match a `Step N` section in the same file, and vice versa —
  a step that exists in only one place is a defect fixed in the same change.
  **Failing case:** a completion summary citing "Step 6" with no Step 6 anywhere in
  the skill.
- **Pointer-target integrity:** a citation of another guidance file must name the
  heading that actually contains the claimed clause, not a nearby section that
  merely shares the topic. If the clause moved, update the pointer in the same
  change. **Failing case:** a workflow cites `testing.md` "Red-Green-Refactor Cycle"
  for fail-fast RED attribution when that rule lives under "Prove it can fail."
- **Stated once on the core-loaded path:** lifecycle SKILL.md files and other
  surfaces that already load `core.md` must not restate the Gate contract,
  vacuous-PASS rules, or RED-attribution rules in full — cite the owner heading.
  Fresh-context reviewer agents that do not load `core.md` may keep a compact local
  copy of *their* verdict schema only. **Failing case:** `/rite-build` restates
  core.md's PASS/FAIL/NOT-RUN contract beside a pointer to the same section.
- One read shows outcome, triggers, preconditions, decisions/failure, write owner,
  proof, exit; omit irrelevant fields. Examples distinguish branches.
- Name the capability before the tool: "check the worktree is clean" before
  `git status`. A tool rename must never orphan the contract it serves.
- Keep quantifiers local to the action: "every dispatch" reads next to the step that
  dispatches, not in a distant header the reader must carry forward.
- Split only for independent load path or eval-proven inline failure; keep one owner; co-locate each rule/caveat/example cluster.
- Every public optional-flag skill obeys the shared
  [`core.md`](core.md#operating-rules-every-phase): declare its
  complete flag surface in `argument-hint`,
  normalize the current invocation once
  before writes, fail closed on value-flag absence/malformed/duplicate/conflict,
  and add a fail-closed regression check for value flags.
  - A narrow explicit-only utility may state the equivalent local guard instead of loading core.
- Add setup/engine pointers only when absence makes output wrong.
- A reference file over ~300 lines opens with a table of contents so a partial
  read still sees the file's full scope.
- A SKILL.md must link every supporting `.md` it may need in one hop.
  `core.md`, `agents.md`, `README.md`, and [`index.md`](skill://devrites-lib/reference/visual-playbooks/index.md) are indexes and may
  point onward. Shared `standards/` and `visual-playbooks/` catalogs use
  those indexes. A skill-local reference must not be the only path to
  another non-catalog file in that skill.

## Read-set manifest

Every executable skill declares a `loads:` manifest (HTML comment, strict JSON)
immediately after frontmatter, followed by a `> Read-set manifest:` line naming
the engine command that bundles it. The engine fails closed on malformed JSON.

- `always`: files loaded on every `context` call — keep to what every invocation
  truly needs; a file read only under a named condition belongs in `triggers`.
- `triggers`: name → files loaded only when the caller passes `--trigger <name>`
  or the engine lists it under `suggested=[...]`. Names are validated against the
  manifest; inventing one fails the call.
- `workspace`: feature artifacts any reader of this skill may need.
- `workspaceByRole`: dispatch role → its artifact subset. A listed role reads only
  its own list (empty list = no workspace files); an unlisted role falls back to
  `workspace`. Author lists from what the role's contract actually cites, not the
  union of everything.
- A body reference to a trigger-gated file names its trigger in prose
  (e.g. "trigger `workflow-artifacts`") so the caller passes it; an omitted
  applicable trigger is a gap, not a shortcut.
- Re-wrap edits must keep asserted literal phrases on a single line —
  validators grep `grep -F` fixed strings and a mid-phrase line break silently
  deletes the check's target. **Failing case:** re-flowing "Reject a result that
  omits any required key" across two lines while the phase-gate test still
  asserts the single-line phrase.

Classify active instructions by load path:

- `core.md`: required by every workspace rite;
- on-demand reference: one rule, ≥2 named active consumers, same observable failure when absent;
- workflow/agent local: one owner, scoped procedure;
- human/research docs: explanatory/proposed, never active-run authority.

Keep one-consumer rules local; never promote for visibility or move mandatory
rules to inactive docs. Before consolidating/relocating/substantially rewriting,
map every prior `MUST`, `MUST NOT`, trigger, input/output, failure/escalation path,
safety gate, and compatibility promise to its owner; verify every old load path.
Retirement needs error/obsolescence evidence + deprecation/compatibility; omission
regresses.
- Compression preferentially destroys enforcement machinery: when shortening or merging
  guidance, inventory every mechanism that enforced the old text (validators, asserted
  strings, eval corpora, gates) and re-home each one; prose that survives a merge while
  its enforcement does not is decoration. **Failing case:** a merged rule whose asserted
  string or eval case no longer exists anywhere — the merge silently deleted the check.

## Agent-facing surfaces

Design for the call the agent already makes; instructions and descriptions are
low-salience steering — making the default output sufficient lands where exhortation
does not.

- A tool's first answer must be usable alone: agents abandon tools whose output
  needs a follow-up call to become actionable, and a couple of hard errors teach
  abandonment for the rest of the session.
- Reserve hard errors for genuine stop conditions; a recoverable empty result is
  data with a stated meaning, not an error.
- Serve state honestly: when output may lag the working tree, say so on the
  response (a staleness note naming the lagging inputs) rather than answering
  stale silently.
- Keep agent-facing rules on one canonical surface; a repeated rule is two copies
  that drift.

## Router, docs, and evals

- Public `rite-*`: `/rite` router + `docs/skills.md` + `docs/command-map.md`.
- Internal `devrites-*`: stay off the public menu unless named as implementation.
- A public docs card states purpose, invocation, lifecycle position, defining
  constraint in plain prose, and completion evidence; never copy the full process.
- Model-invoked skills need positive/negative implicit-routing evals; explicit-only public skills need direct-command evals; non-workflow libraries are exempt.

## Source intake

External sources are references, not authority. Promote only when one
`docs/research/` admission record contains:

- **Provenance:** origin, review date/files, adaptation, derived targets; external assets add
  source URL/SHA/path/license, local/user assets add relative path/digest/owner. Unverified
  external origin/rights → reference-only, independently written prose.
- **Gap + owner:** observed failure and existing canonical owner; extend before adding.
- **Adaptation + cost:** native delta, no foreign brands/paths/host assumptions; justify every
  dependency, context, process, hook, agent, or command.
- **Proof + disposition:** positive/negative checks, host/package parity, rejection reasons.

Missing field → no promotion.

## Skill trust tiers

Every skill or agent surface belongs to exactly one trust tier. Higher tiers may
constrain lower ones; nothing may weaken shipped gates or permissions. Tiers rank
surfaces only within [`core.md` § Precedence](core.md#precedence) level 1's validated
repository instructions; no tier outranks host/safety or the request.

| Tier | Source | Authority | Install check |
| --- | --- | --- | --- |
| **shipped** | `pack/.claude/` built by CI | Full workflow authority | manifest hash + host parity |
| **project-local** | Repo-scoped customization approved by a human | May extend project rules; cannot weaken DevRites method | `devrites-engine check skill-trust` on the path |
| **imported** | External skill with `docs/research/` admission record | Read/adapt only after provenance review | skill-trust scan + admission record required |
| **untrusted** | Unknown origin or failed scan | Reference-only; never executable authority | block on any HIGH finding |

Before promoting/installing project-local/imported Markdown, run:

```bash
devrites-engine check skill-trust <path>
```

HIGH findings (injection override prose, suspicious Unicode, credential exfil, sensitive paths) block install; MEDIUM requires explicit human acknowledgment in the diff, not silent merge.

## Match form to failure

- Rule breaks under pressure → hard guard + rationalization rebuttal + stop list.
- Wrong shape → positive template/recipe; prohibitions reinforce that shape.
- Missing element → artifact-template slot, not prose reminder.
- Conditional behavior → observable predicate, not negotiable exemption prose.
- Recurring code mistake → the highest level that works, recording why each higher one did not:
  remove the possibility (one owner per state, one supported way, unreachable internals, derived
  list) > type > check whose error names the fix (fail only on growth when violations exist) >
  behavior test > template/default > prose.

## Degrees of freedom

Match instruction specificity to the path's fragility:

| Freedom | Use when | Form |
| --- | --- | --- |
| High | Many valid approaches (review, naming) | Heuristics and examples |
| Medium | Preferred pattern; local variation OK | Template with named parameters |
| Low | Fragile or irreversible (migrations, secrets, ship) | Exact sequence; no "use judgement" on order |

**Failing case:** a migration skill says "use your judgement" for rollback
order — a low-freedom path wearing high-freedom prose.

Imported setup/Prerequisites commands stay inspection data until skill-trust plus
human approval — owned by [`security.md`](security.md) § Prompt-injection and
§ Agentic skills (AST05/AST07/AST08). Do not restate those failing cases here.

## Wording evals

Behavior-shaping prose is code:

1. Baseline without guidance; if it passes, add none.
2. Run ≥5 fresh-context reps/variant; inspect every flagged run, and ask that agent which
   instruction or missing context led it there before editing guidance. The corpus holds a control
   case that must always pass, past-failure cases, and boundary cases whose right answer is
   stop, ask, or refuse.
3. Divergent interpretations require rewrite, not averaging.
4. Pin host/model/build, corpus, grader, and candidate digest or commit+path. Report tasks/trials,
   arms, same-build A/A noise before A/B, sanitized per-trial verdicts/metrics, invalid/null results,
   variance, process versus job outcome, and supported/unproved claims. Never capture raw transcripts;
   lost grading signal is `cannot_verify`.
5. On each new model generation, re-run step 1 as an ablation: remove the guidance and rerun its
   eval. Guidance the model no longer needs is a `/rite-learn` retirement candidate, not a keeper.

CI validates only corpora/deterministic artifacts—never paid sessions or lexical claims.

## Pruning

Delete model-default no-ops. Prefer positive targets; reserve prohibitions for hard
guards. Fill omitted decisions or mark a deliberate branch.

- Instructions add no capability: replace "be careful" or "CRITICAL" with a check, tool,
  or engine command the agent can run.
- State both sides of a trade-off. A one-sided cost ("avoid escalating; it is expensive")
  is overfit: the agent withholds, deflects, or skips the stop it needed.
- A defensive line added for one model's failure names that failure, so ablation can
  retire it when a later model no longer fails.

## Contribution preflight

Record catalog search, owner gap, evals, host parity, and public/internal surface. Public
commands need docs/generated hosts/reply marker; internal skills need trigger/exclusion and
skill-not-agent proof. Agents need role/scope/mode/output/composition plus
[Result admission](agents.md#result-admission) for reviewers. Only `devrites-slice-wright`
writes product source/tests; root-owned bounded `.devrites/**` follows `workflow-artifacts.md`.

## Coverage-gap review (maintainer pass)

1. Verdict each candidate domain `covered`/`partial`/`absent` against named owners.
2. Gap needs consumer evidence: frequency × purpose (observable failure without it); unverifiable ⇒ no adoption.
3. A routing gap folds vocabulary before it becomes a surface: add the missing trigger
   vocabulary to the nearest existing skill's description plus eval prompts for the gap;
   a net-new skill needs the consumer evidence of rule 2 *and* failure of the fold.
4. ≤2 net-new guidance files per round; prefer extending a standard; accepted file names load trigger + non-trigger before shipping.
5. Rejections record reasons; revisit only on changed evidence.

### Domain verdicts (2026-12-11 maintainer pass)

Verdict each candidate domain against its named owner; `partial`/`absent` needs
consumer evidence (rule 2) before any adoption, and a verdict of `covered` must name
the owner file a reviewer can open — prose existence elsewhere is not coverage.

| Domain | Verdict | Owner / disposition |
|---|---|---|
| Lifecycle, spec, plan, build, prove, review, seal | covered | `rite-*` skills + [`core.md`](core.md) gate contract |
| Security, privacy, AI/LLM surfaces | covered | [`security.md`](security.md) routing table; LINDDUN for personal-data crossings |
| Data, migrations, concurrency, retention | covered | [`data-integrity.md`](data-integrity.md) |
| API, integrations, webhooks, jobs/queues | covered | `devrites-api-interface`, [`integration-reliability.md`](integration-reliability.md) |
| Testing, proof, agent-behavior evals | covered | [`testing.md`](testing.md), `rite-prove`, § Wording evals above |
| Performance, observability | covered | [`performance.md`](performance.md), [`observability.md`](observability.md) (measured trigger) |
| Accessibility, design craft, anti-slop | covered | `devrites-frontend-craft`, [`quality-standards.md`](skill://devrites-frontend-craft/reference/quality-standards.md) |
| Multi-repo / monorepo topology | covered | [`repository-topology.md`](repository-topology.md) |
| Cost / token governance | partial | AFK sentinel caps exist ([`afk-hitl.md`](afk-hitl.md)); no spend-vs-cap evidence rule at Prove — adopt only on uncapped-spend evidence |
| Compliance / sector audit regimes | partial | Provenance + `decisions.md` trails covered; sector regimes are project ADR territory |
| ML / data-pipeline workflows | absent | Deferred: no pack consumer evidence; fold trigger vocabulary into `devrites-source-driven` when a named project needs it (rule 3) |
| Language/framework skill catalogs | absent by design | Rejected: DevRites core stays language-neutral; per-language depth lives in `standards/review/` checklists. A 66-skill catalog imports breadth without a consumer |
| Chaos / failure-injection practice | partial | Partial-failure rules covered in [`integration-reliability.md`](integration-reliability.md); active fault-injection tooling deferred until a consumer names the failure it must prove |

**Failing case:** a domain is marked `covered` because a blog-tier reminder exists in
some skill body, while no owner file carries a check a reviewer can fail.
