package lib

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/devrites/devrites/internal/devritespaths"
	"github.com/devrites/devrites/internal/markdowntext"
	"github.com/devrites/devrites/internal/parallel"
	"github.com/devrites/devrites/internal/state"
)

// dispatch.go: launch-wave barrier for host-native agent dispatch. Hosts own
// the actual agent sessions; this command owns the wave state machine so a
// fan-out cannot silently degrade to serial (open -> every role started ->
// seal -> returns -> complete). start/return also auto-record metrics events.
//
//	devrites-engine dispatch <slug> <sub> [--phase p] [--wave w] [--role r] [--prepare-for <parent-source> | --sequence-research] [--handle h] [--reason s] [--slice SLICE-###] [--reslice-review <DRIFT-ID>] [--contract <file>] [--packet <file>] [--outcome findings|no-findings|gap] [--result <file>] [--all] [--claim-session <id> --claim <path>... [--claim-ttl <minutes>]] [--release] [--path <path>...]

const dispatchUsage = `usage: devrites-engine dispatch <slug> <open|check-spawn|start|seal|return|status|abandon|park|resume|attribute> [--phase p] [--wave w] [--role r] [--prepare-for <parent-source> | --sequence-research] [--handle h] [--reason s] [--slice SLICE-###] [--reslice-review <DRIFT-ID>] [--contract <file>] [--packet <file>] [--outcome findings|no-findings|gap] [--result <file>] [--all] [--claim-session <id> --claim <path>... [--claim-ttl <minutes>]] [--release] [--path <path>...]

Wave barrier for parallel agent dispatch: seal fails until every declared
role has a distinct handle; return fails before seal. The start that gives
the last role its handle seals the wave; seal on a sealed wave is a no-op.
open --claim-session --claim records one file claim for the wave and fails,
creating no wave, while a live foreign session holds a path; the return that
completes the wave releases it, and abandon keeps it unless --release (any
host-confirmed terminal path without a completing return, such as a stop or a
refused launch). Wave IDs are single-use, including abandoned waves; retries
need a fresh ID and never inherit or release an earlier wave's claim.
Canonical Autocomplete at effective cap>1 shares bounded preparation membership
across Spec through Vet; legacy authority retains immediate-successor checks.
Open-only --prepare-for binds allowed native roles to an exact immediate parent.
Open-only --sequence-research admits evidence-scout investigation, not preparation
credit or writer authority. Open reserves every role against native host capacity;
oversized required rosters must split into sealable subwaves retaining full review.
Run check-spawn --wave immediately before each native spawn, then record start.
This rechecks immutable preparation bindings and reservations; start records late
host facts even if authority changed. Returns and abandonment remain settleable.
park records a source-owned concrete hold after every source actor settles. Root
must park before clearing a hold. resume clears that marker only after canonical
identity, resolved holds and preparation capacity are rechecked under controller lock.
Native starts, returns and abandonment retain subsecond timestamps. abandon
--release also retains host-terminal confirmation, even without a claim or when
its owned claim was already released; a failed release does not certify termination.
Finalization requires every launched
role to settle, and abandoned writers need actual returns or this confirmation.
An abandoned reviewer or proof-runner still needs a later complete account in
the same phase, role and slice subject; rerun abandon on a legacy record to
record reconciliation time first.
An abandoned writer's unreleased claim blocks overlapping writers across every
live or archived feature in this repository, even in the same session or after
TTL expiry, until explicit release or proven host termination.
return --handle, when supplied, must match the role's recorded host handle.
An abandoned nonterminal return requires that exact --handle; terminal abandonment
refuses returns. Record a late start before settling an unrecorded retained actor.
Completed return replay requires the exact recorded role and --handle and only
reconciles claim release; failed release exits nonzero without undoing the return.
status --wave exits
nonzero until that wave is complete; bare status lists every open, sealed,
or abandoned wave, folds complete waves into one count line (--all lists
them too), and exits nonzero while any wave is open or sealed (abandoned
waves are listed only).
A complete wave cannot be abandoned. return --outcome records the role's
Outcome line in metrics.jsonl, so metrics summary reports reviewer yield.
For a reviewer role, return --result <file> stores the return verbatim as
packets/<wave>-<role>.return.md (never overwritten), derives the outcome
from its Outcome/Counts head (malformed records gap), refuses an --outcome
that disagrees, and records its Finding: keys for metrics summary.
Reviewer returns require --result or --outcome; omitting both leaves the role pending.

A build wave with a wright role must name its slice(s) with --slice; a vet
wave may (slice-bound recheck), and so may a reviewer-only wave (uncapped),
which keys its --result findings on that slice. A --result file may already
be the packets/ path; it is then kept as the stored return. Every 5 rounds of one kind on one slice, the
next open is blocked until --reslice-review names a drift.md
"## <DRIFT-ID>" heading for that slice. Under .devrites/AFK max_parallel >= 2,
a build wright wave that leaves parallel select --from-plan picks unstarted is
blocked until evidence.md records "serial: <skipped ids> — <reason>". A repair
round or a running lease slice does not waive those picks. A wave naming two
or more slices needs one slice-wright.<SLICE-ID> role per slice; one shared
role has one handle, so the other slices never start. HITL is never width-blocked.

Root-edit tripwire (ADR-0038): the first open records tree-baseline.json
(dirty product paths outside .devrites/ and .scratch/, accepted as user work);
the return that completes a wright wave (any phase) takes in its slice write
sets and claim paths. open is BLOCKED while a dirty product path changed since
that baseline with no live claim or in-flight wright wave (any phase) covering
it, unless the new wright wave (any phase) takes the path on (--claim or a
slice write set). attribute --reason <evidence> --path <path>... records owner
work, gate output, a standalone wright, or a sanctioned root write for flagged
paths. The engine never reverts a file.

A build wright wave open in a git project records the work tree as a tree
object (tree in dispatch.json); check windows --since-dispatch <wave> diffs
against it to catch tests that lost assertions between same-tree rounds.
`

// wrightRoundsPerReview is how many build wright rounds (or slice-bound Vet
// rechecks) one slice may take before (and after each) reslice review.
// Recovery itself stays unbounded; the cap only forces the split question
// onto the record.
const wrightRoundsPerReview = 5

type dispatchFile struct {
	Waves       map[string]*dispatchWave `json:"waves"`
	PoolParking *poolParkingRecord       `json:"pool_parking,omitempty"`
}

type dispatchWave struct {
	Phase            string                   `json:"phase"`
	State            string                   `json:"state"` // open, sealed, abandoned, complete
	Reason           string                   `json:"reason,omitempty"`
	AbandonedAt      string                   `json:"abandoned_at,omitempty"`
	TerminalAt       string                   `json:"terminal_at,omitempty"`
	Roles            map[string]*dispatchRole `json:"roles"`
	Slices           []string                 `json:"slices,omitempty"`
	ResliceReview    string                   `json:"reslice_review,omitempty"`
	ResliceReviewed  []string                 `json:"reslice_reviewed,omitempty"`
	Claim            string                   `json:"claim,omitempty"`
	ClaimSession     string                   `json:"claim_session,omitempty"`
	Tree             string                   `json:"tree,omitempty"`             // work tree at a build wright open, for check windows --since-dispatch
	ControllerBatch  string                   `json:"controller_batch,omitempty"` // cohort admission identity, not evidence of actor checkout
	AdmittedPaths    map[string][]string      `json:"admitted_paths,omitempty"`   // immutable normalized write sets, keyed by source-local slice
	PreparationFor   string                   `json:"preparation_for,omitempty"`
	SequenceResearch bool                     `json:"sequence_research,omitzero"`
	PoolRoot         string                   `json:"pool_root,omitempty"`
	PoolSource       string                   `json:"pool_source,omitempty"`
	PoolParent       string                   `json:"pool_parent,omitempty"`
	PoolPosition     int                      `json:"pool_position,omitzero"`
}

// dispatchClaim carries the wave-claim flags; ttl 0 means unset.
type dispatchClaim struct {
	session string
	paths   []string
	ttl     int
	release bool
}

func waveStarted(w *dispatchWave) bool {
	for _, r := range w.Roles {
		if r != nil && r.StartedAt != "" {
			return true
		}
	}
	return false
}

type dispatchRole struct {
	Handle     string `json:"handle,omitempty"`
	StartedAt  string `json:"started,omitempty"`
	Returned   bool   `json:"returned,omitzero"`
	ReturnedAt string `json:"returned_at,omitempty"`
}

func dispatchPath(root, slug string) string {
	return filepath.Join(devritespaths.FeatureDir(root, slug), "dispatch.json")
}

func loadDispatch(root, slug string) (*dispatchFile, string, error) {
	return loadDispatchFile(dispatchPath(root, slug))
}

func loadDispatchFile(path string) (*dispatchFile, string, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- path is a validated feature workspace artifact
	if os.IsNotExist(err) {
		return &dispatchFile{Waves: map[string]*dispatchWave{}}, path, nil
	}
	if err != nil {
		return nil, path, err
	}
	f, err := decodeDispatch(data)
	return f, path, err
}

func decodeDispatch(data []byte) (*dispatchFile, error) {
	f := &dispatchFile{}
	if err := json.Unmarshal(data, f); err != nil {
		return nil, fmt.Errorf("dispatch.json is not valid JSON: %w", err)
	}
	if f.Waves == nil {
		return nil, fmt.Errorf("dispatch.json is malformed (missing waves)")
	}
	if p := f.PoolParking; p != nil {
		_, stampErr := time.Parse(time.RFC3339Nano, p.ParkedAt)
		if !devritespaths.ValidSlug(p.Root) || !devritespaths.ValidSlug(p.Source) || p.Position < 1 || p.Position == 1 && p.Parent != "" || p.Position > 1 && !devritespaths.ValidSlug(p.Parent) || strings.TrimSpace(p.Reason) == "" || stampErr != nil {
			return nil, fmt.Errorf("dispatch.json has malformed source parking binding")
		}
	}
	// Validate every account before any caller can use or mutate the ledger.
	for name, w := range f.Waves {
		if w == nil || strings.TrimSpace(name) == "" || strings.TrimSpace(w.Phase) == "" || len(w.Roles) == 0 ||
			!slices.Contains([]string{"open", "sealed", "complete", "abandoned"}, w.State) {
			return nil, fmt.Errorf("wave %q is malformed (invalid phase, state or roles)", name)
		}
		if w.PoolSource != "" || w.PoolRoot != "" || w.PoolParent != "" || w.PoolPosition != 0 {
			if !devritespaths.ValidSlug(w.PoolSource) || !devritespaths.ValidSlug(w.PoolRoot) || w.PoolPosition < 1 || w.PoolPosition == 1 && w.PoolParent != "" || w.PoolPosition > 1 && !devritespaths.ValidSlug(w.PoolParent) || !preparationPhase(strings.ToLower(w.Phase)) || w.SequenceResearch {
				return nil, fmt.Errorf("wave %q has malformed canonical preparation binding", name)
			}
		}
		purpose := preparationPurpose{parent: w.PreparationFor, research: w.SequenceResearch}
		if purpose.parent != "" || purpose.research {
			roles := make([]string, 0, len(w.Roles))
			for role := range w.Roles {
				roles = append(roles, role)
			}
			if err := purpose.validate(w.Phase, roles, false); err != nil {
				return nil, fmt.Errorf("wave %q has invalid preparation purpose: %w", name, err)
			}
		}
		handles := map[string]bool{}
		allStarted, allReturned := true, true
		for role, r := range w.Roles {
			if r == nil || strings.TrimSpace(role) == "" {
				return nil, fmt.Errorf("wave %q role %q is malformed (missing account)", name, role)
			}
			started := r.Handle != ""
			if started != (r.StartedAt != "") || r.Returned != (r.ReturnedAt != "") ||
				(r.Returned && !started) || (started && handles[r.Handle]) ||
				(w.State == "open" && r.Returned) ||
				((w.State == "sealed" || w.State == "complete") && !started) ||
				(w.State == "complete" && !r.Returned) {
				return nil, fmt.Errorf("wave %q role %q is malformed (inconsistent start or return)", name, role)
			}
			allStarted = allStarted && started
			allReturned = allReturned && r.Returned
			if started {
				start, startErr := time.Parse(time.RFC3339Nano, r.StartedAt)
				if startErr != nil {
					return nil, fmt.Errorf("wave %q role %q is malformed (invalid start timestamp)", name, role)
				}
				if r.Returned {
					end, endErr := time.Parse(time.RFC3339Nano, r.ReturnedAt)
					if endErr != nil || end.Before(start) {
						return nil, fmt.Errorf("wave %q role %q is malformed (invalid return timestamp)", name, role)
					}
				}
			}
			if started {
				handles[r.Handle] = true
			}
		}
		if (w.State == "open" && allStarted) || (w.State == "sealed" && allReturned) {
			return nil, fmt.Errorf("wave %q is malformed (inconsistent barrier state)", name)
		}
		if w.AbandonedAt != "" {
			if _, err := time.Parse(time.RFC3339Nano, w.AbandonedAt); err != nil || w.State != "abandoned" {
				return nil, fmt.Errorf("wave %q is malformed (invalid abandonment timestamp)", name)
			}
		}
		if w.TerminalAt != "" {
			terminal, err := time.Parse(time.RFC3339Nano, w.TerminalAt)
			abandoned, abandonErr := time.Parse(time.RFC3339Nano, w.AbandonedAt)
			if err != nil || abandonErr != nil || w.State != "abandoned" || terminal.Before(abandoned) {
				return nil, fmt.Errorf("wave %q is malformed (invalid terminal timestamp)", name)
			}
			for _, account := range w.Roles {
				for _, stamp := range []string{account.StartedAt, account.ReturnedAt} {
					if stamp != "" {
						at, _ := time.Parse(time.RFC3339Nano, stamp)
						if terminal.Before(at) {
							return nil, fmt.Errorf("wave %q is malformed (terminal timestamp precedes account)", name)
						}
					}
				}
			}
		}
	}
	return f, nil
}

func saveDispatch(path string, f *dispatchFile) error {
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return state.AtomicWrite(path, data, 0o600)
}

func nowStamp() string { return time.Now().UTC().Format(time.RFC3339Nano) }

// RunDispatch implements the dispatch wave state machine.
//
// Preparation-purpose flags apply to open only; ordinary early-phase admission
// and context generation share immediate-successor validation.
func RunDispatch(root string, args []string, stdout, stderr io.Writer) int {
	var slug, sub, phase, wave, role, handle, reason, review, contract, packet, outcome, result string
	var roles, sliceIDs []string
	var positional []string
	all := false
	var purpose preparationPurpose
	var claim dispatchClaim
	var attributed []string
	for i := 0; i < len(args); i++ {
		value := argAt(args, i+1)
		switch args[i] {
		case "--prepare-for":
			if purpose.parent != "" {
				fmt.Fprintln(stderr, "dispatch: duplicate --prepare-for")
				return 2
			}
			if value == "" || strings.HasPrefix(value, "-") {
				fmt.Fprintln(stderr, "dispatch: --prepare-for requires a parent source")
				return 2
			}
			purpose.parent = value
		case "--sequence-research":
			purpose.research = true
			continue
		case "--phase":
			phase = value
		case "--wave":
			wave = value
		case "--role":
			roles = append(roles, value)
			role = value
		case "--handle":
			handle = value
		case "--reason":
			reason = value
		case "--slice":
			sliceIDs = append(sliceIDs, value)
		case "--reslice-review":
			review = value
		case "--contract":
			contract = value
		case "--packet":
			packet = value
		case "--outcome":
			outcome = value
		case "--result":
			result = value
		case "--claim-session":
			claim.session = value
		case "--claim":
			claim.paths = append(claim.paths, value)
		case "--path":
			attributed = append(attributed, value)
		case "--claim-ttl":
			n, err := strconv.Atoi(value)
			if err != nil {
				fmt.Fprintf(stderr, "dispatch: --claim-ttl expects minutes, got %q\n", value)
				return 2
			}
			claim.ttl = min(max(n, claimMinTTL), claimMaxTTL)
		case "--release":
			claim.release = true
			continue
		case "--all":
			all = true
			continue
		default:
			if strings.HasPrefix(args[i], "-") {
				fmt.Fprintf(stderr, "dispatch: unknown flag %q\n", args[i])
				return 2
			}
			positional = append(positional, args[i])
			continue
		}
		i++
	}
	if len(positional) != 2 {
		fmt.Fprint(stderr, dispatchUsage)
		return 2
	}
	slug, sub = positional[0], positional[1]
	if purpose.parent != "" || purpose.research {
		if sub != "open" {
			fmt.Fprintln(stderr, "dispatch: preparation purpose applies to open only")
			return 2
		}
		if err := purpose.validate(phase, roles, false); err != nil {
			fmt.Fprintf(stderr, "dispatch: %v\n", err)
			return 2
		}
	}
	if sub != "open" && (claim.session != "" || len(claim.paths) > 0 || claim.ttl != 0) {
		fmt.Fprintln(stderr, "dispatch: --claim-session, --claim, and --claim-ttl apply to open only")
		return 2
	}
	if sub != "abandon" && claim.release {
		fmt.Fprintln(stderr, "dispatch: --release applies to abandon only")
		return 2
	}
	if sub != "attribute" && len(attributed) > 0 {
		fmt.Fprintln(stderr, "dispatch: --path applies to attribute only")
		return 2
	}
	if _, err := devritespaths.ExistingFeatureDirChecked(root, slug); err != nil {
		fmt.Fprintf(stderr, "dispatch: %v\n", err)
		return 2
	}
	if sub == "attribute" {
		return attributeEdits(root, slug, reason, attributed, stdout, stderr)
	}
	// Serialize load-modify-save so concurrent start/return calls never lose
	// an update and strand the wave short of complete.
	code := 0
	recordedReturn := false
	mutate := func() error {
		return state.WithFeatureLock(root, slug, func() error {
			// Controller → feature → claims; never acquire another feature.
			return state.WithLock(claimsPath(root)+".lock", func() error {
				code = dispatchLocked(root, slug, sub, phase, wave, role, handle, reason, roles, sliceIDs, review, contract, packet, outcome, result, all, claim, purpose, stdout, stderr, &recordedReturn)
				return nil
			})
		})
	}
	// Global/host reservations serialize settlement too; standalone overrides
	// retain their feature lock without requiring a confined controller root.
	mode, modeErr := autocompleteMode(root)
	_, hostSet := os.LookupEnv("DEVRITES_HOST_CAPACITY")
	controllerOpen := sub != "status" && (mode || modeErr != nil || hostSet || purpose.parent != "" || purpose.research)
	var lockErr error
	if controllerOpen {
		lockErr = parallel.WithControlLock(root, mutate)
	} else {
		lockErr = mutate()
	}
	if err := lockErr; err != nil {
		fmt.Fprintf(stderr, "dispatch: %v\n", err)
		return 3
	}
	if recordedReturn {
		mode, err := autocompleteMode(root)
		if err != nil {
			fmt.Fprintf(stderr, "dispatch: return recorded; global scheduling: %v\n", err)
			return 3
		}
		if mode {
			lines, err := FrontierLines(root, slug)
			if err != nil {
				fmt.Fprintf(stderr, "dispatch: return recorded; global scheduling: %v\n", err)
				return 3
			}
			for _, line := range lines {
				fmt.Fprintln(stdout, line)
			}
		}
	}
	return code
}

func dispatchLocked(root, slug, sub, phase, wave, role, handle, reason string, roles, sliceIDs []string, review, contract, packet, outcome, result string, all bool, claim dispatchClaim, purpose preparationPurpose, stdout, stderr io.Writer, recordedReturn *bool) int {
	f, path, err := loadDispatch(root, slug)
	if err != nil {
		fmt.Fprintf(stderr, "dispatch: %v\n", err)
		return 3
	}

	fail := func(format string, a ...any) int {
		fmt.Fprintf(stderr, "dispatch: "+format+"\n", a...)
		return 3
	}
	getWave := func() *dispatchWave {
		w := f.Waves[wave]
		if w == nil {
			return nil
		}
		return w
	}

	switch sub {
	case "park", "resume":
		pool, err := evaluatePreparationPool(root, slug, f)
		if err != nil {
			return fail("BLOCKED: %v", err)
		}
		if !pool.enabled {
			return fail("parking/resume requires canonical Autocomplete preparation pool")
		}
		e := pool.entry(slug)
		if e == nil || e.missing {
			return fail("source %s is outside canonical pool", slug)
		}
		if e.retained {
			return fail("source %s retains unresolved host roles; settle every role before parking/resume", slug)
		}
		if sub == "park" {
			if f.PoolParking != nil {
				fmt.Fprintf(stdout, "dispatch: source %s already durably parked\n", slug)
				return 0
			}
			if e.parked == "" {
				return fail("park requires a concrete source hold or frontier-blocked target record")
			}
			f.PoolParking = &poolParkingRecord{Root: pool.mapping[1], Source: slug, Parent: e.parent, Position: e.position, Reason: e.parked, ParkedAt: nowStamp()}
		} else {
			if f.PoolParking == nil {
				return fail("source %s has no durable parking record", slug)
			}
			f.PoolParking = nil
			pool, err = evaluatePreparationPool(root, slug, f)
			if err != nil {
				return fail("BLOCKED: %v", err)
			}
			if err := pool.admit(slug, preparationPurpose{}); err != nil {
				return fail("BLOCKED: %v", err)
			}
		}
		if err := saveDispatch(path, f); err != nil {
			return fail("%v", err)
		}
		fmt.Fprintf(stdout, "dispatch: source %s %s recorded; refresh frontier\n", slug, sub)
		return 0

	case "open":
		if phase == "" || wave == "" || len(roles) == 0 {
			fmt.Fprint(stderr, dispatchUsage)
			return 2
		}
		if prev := getWave(); prev != nil {
			return fail("wave %q already exists (state %s)", wave, prev.State)
		}
		w := &dispatchWave{Phase: phase, State: "open", Roles: map[string]*dispatchRole{}, Slices: sliceIDs, PreparationFor: purpose.parent, SequenceResearch: purpose.research}
		for _, r := range roles {
			if w.Roles[r] != nil {
				return fail("duplicate role %q in wave", r)
			}
			w.Roles[r] = &dispatchRole{}
		}
		if err := lintKnownRoles(root, phase, roles); err != nil {
			return fail("BLOCKED: %v", err)
		}
		mode, modeErr := autocompleteMode(root)
		if modeErr != nil {
			return fail("BLOCKED: %v", modeErr)
		}
		_, hostSet := os.LookupEnv("DEVRITES_HOST_CAPACITY")
		if mode || hostSet || purpose.parent != "" || purpose.research {
			if err := hostWaveAdmission(root, slug, f, len(w.Roles)); err != nil {
				return fail("BLOCKED: %v", err)
			}
		}
		notices, err := preparationAdmission(root, slug, phase, purpose, f)
		if err != nil {
			return fail("BLOCKED: %v", err)
		}
		for _, notice := range notices {
			fmt.Fprintln(stdout, notice)
		}
		if preparationPhase(strings.ToLower(phase)) && !purpose.research {
			pool, err := evaluatePreparationPool(root, slug, f)
			if err != nil {
				return fail("BLOCKED: %v", err)
			}
			if pool.enabled {
				if err := pool.admit(slug, purpose); err != nil {
					return fail("BLOCKED: %v", err)
				}
				for _, r := range roles {
					if !preparationRole(strings.ToLower(phase), roleBase(r)) {
						return fail("role %q is not permitted for canonical preparation", r)
					}
				}
				if err := pool.hostPreparationAdmission(root, slug, f, len(w.Roles)); err != nil {
					return fail("BLOCKED: %v", err)
				}
				e := pool.entry(slug)
				w.PoolRoot, w.PoolSource, w.PoolParent, w.PoolPosition = pool.mapping[1], slug, e.parent, e.position
			}
		}
		if isBuildWrightWave(w) {
			binding, notices, err := autocompleteWriterAdmission(root, slug, w, f)
			if err != nil {
				return fail("BLOCKED: %v", err)
			}
			w.ControllerBatch = binding
			for _, notice := range notices {
				fmt.Fprintln(stdout, notice)
			}
		}
		rounds, code := admitWrightRounds(root, slug, f, w, review, stderr)
		if code != 0 {
			return code
		}
		if isBuildWrightWave(w) {
			if err := lintWrightContractFor(root, slug, contract); err != nil {
				return fail("BLOCKED: %v", err)
			}
			if err := lintPacketDiffs(root, slug, contract, false); err != nil {
				return fail("BLOCKED: %v", err)
			}
		}
		for _, r := range roles {
			if isReviewerRole(r) {
				if err := lintReviewerWavePacket(packet, roles); err != nil {
					return fail("BLOCKED: %v", err)
				}
				if strings.EqualFold(phase, "review") || strings.EqualFold(phase, "seal") {
					if err := lintReviewCandidate(root, slug, packet); err != nil {
						return fail("BLOCKED: %v", err)
					}
				} else if err := lintPacketDiffs(root, slug, packet, false); err != nil {
					return fail("BLOCKED: %v", err)
				}
				break
			}
		}
		var claimPaths []string
		if len(claim.paths) > 0 {
			claimPaths, err = normalizeClaimPaths(claim.paths)
			if err != nil {
				return fail("%v", err)
			}
		}
		admissionPaths := slices.Clone(claimPaths)
		if isWrightWave(w) {
			if len(w.AdmittedPaths) > 0 {
				for _, id := range w.Slices {
					admissionPaths = append(admissionPaths, w.AdmittedPaths[id]...)
				}
			} else {
				admissionPaths = append(admissionPaths, sliceWriteSet(root, slug, w.Slices)...)
			}
		}
		if len(claimPaths) == 0 {
			if err := checkWriterClaimsLocked(root, claim.session, admissionPaths); err != nil {
				return fail("BLOCKED: %v", err)
			}
		}
		if err := openTripwire(root, slug, w, claim.paths); err != nil {
			return fail("BLOCKED: %v", err)
		}
		if claim.session != "" || len(claim.paths) > 0 || claim.ttl != 0 {
			if claim.session == "" || len(claim.paths) == 0 {
				fmt.Fprintln(stderr, "dispatch: --claim-session and --claim go together (--claim-ttl needs both)")
				return 2
			}
			if !validSession(claim.session) {
				fmt.Fprintln(stderr, "claim: --session is required (1-128 chars: letters, digits, - _ . : /)")
				return 2
			}
			// The ledger lock spans admission, claim append, and publication.
			id, code := claimAddLocked(claimsPath(root), claim.session, "dispatch wave "+wave, cmp.Or(claim.ttl, claimDefaultTTL), claimPaths, admissionPaths, stdout, stderr)
			if code != 0 {
				return code
			}
			w.Claim, w.ClaimSession = id, claim.session
		}
		if project, _, ok := treeProject(root); ok && isBuildWrightWave(w) {
			// Uncommitted rounds look like additions against HEAD; this snapshot
			// is the round's own base. A failed snapshot never blocks the open.
			if tree, err := worktreeTree(project); err != nil {
				fmt.Fprintf(stderr, "dispatch: WARNING: wave %s tree snapshot not recorded: %v\n", wave, err)
			} else {
				w.Tree = tree
			}
		}
		if w.PoolSource != "" {
			pool, err := evaluatePreparationPool(root, slug, f)
			if err == nil && !pool.enabled {
				err = fmt.Errorf("canonical preparation authority changed before publication")
			}
			if err == nil {
				err = pool.admit(slug, purpose)
			}
			if err != nil {
				if w.Claim != "" {
					_, _ = releaseClaim(root, w.ClaimSession, w.Claim)
				}
				return fail("BLOCKED: %v", err)
			}
		}
		f.Waves[wave] = w
		if err := saveDispatch(path, f); err != nil {
			if w.Claim != "" {
				_, _ = releaseClaim(root, w.ClaimSession, w.Claim)
			}
			return fail("%v", err)
		}
		fmt.Fprintf(stdout, "dispatch: wave %s open, %d roles declared\n", wave, len(roles))
		if err := ensureTreeBaseline(root, slug, stdout); err != nil {
			fmt.Fprintf(stderr, "dispatch: WARNING: %s not recorded: %v\n", treeBaselineFile, err)
		}
		for _, line := range rounds {
			fmt.Fprintln(stdout, line)
		}
		return 0

	case "check-spawn":
		w := getWave()
		if w == nil || w.State != "open" {
			return fail("wave %q is not open", wave)
		}
		if role != "" && (w.Roles[role] == nil || w.Roles[role].StartedAt != "") {
			return fail("role %q is not awaiting spawn", role)
		}
		if err := hostWaveAdmission(root, slug, f, 0); err != nil {
			return fail("BLOCKED: %v", err)
		}
		if w.PoolSource != "" {
			pool, err := evaluatePreparationPool(root, slug, f)
			if err != nil {
				return fail("BLOCKED: %v", err)
			}
			if !pool.enabled {
				return fail("preparation authority changed; reconcile reserved wave before spawning")
			}
			if err := pool.admit(slug, preparationPurpose{parent: w.PreparationFor}); err != nil {
				return fail("BLOCKED: %v", err)
			}
		}
		fmt.Fprintf(stdout, "dispatch: wave %s spawn reservation valid; spawn then record start immediately\n", wave)
		return 0

	case "start":
		w := getWave()
		if w == nil || w.State != "open" && !(w.State == "abandoned" && w.TerminalAt == "") {
			return fail("wave %q is not open (state %s)", wave, waveState(w))
		}
		r := w.Roles[role]
		if r == nil {
			return fail("role %q not declared in wave %q", role, wave)
		}
		if handle == "" {
			return fail("--handle is required (host agent id)")
		}
		for name, other := range w.Roles {
			if name != role && other.Handle == handle {
				return fail("handle %q already used by role %q — distinct handle required", handle, name)
			}
		}
		if r.Handle != "" {
			return fail("role %q already started (handle %q)", role, r.Handle)
		}
		if w.State == "abandoned" && w.AbandonedAt == "" {
			w.AbandonedAt = nowStamp()
		}
		r.Handle = handle
		r.StartedAt = nowStamp()
		// Handles are distinct (checked above), so the last start seals at launch.
		sealed := w.State == "open"
		for _, o := range w.Roles {
			if o.Handle == "" {
				sealed = false
			}
		}
		if sealed {
			w.State = "sealed"
		}
		if err := saveDispatch(path, f); err != nil {
			return fail("%v", err)
		}
		recordMetric(root, slug, w.Phase, "dispatch", role, 0)
		fmt.Fprintf(stdout, "dispatch: %s started (handle %s)\n", role, handle)
		if sealed {
			fmt.Fprintf(stdout, "dispatch: wave %s sealed (%d roles)\n", wave, len(w.Roles))
		}
		return 0

	case "seal":
		w := getWave()
		if w != nil && w.State == "sealed" {
			fmt.Fprintf(stdout, "dispatch: wave %s already sealed (%d roles)\n", wave, len(w.Roles))
			return 0
		}
		if w == nil || w.State != "open" {
			return fail("wave %q is not open (state %s)", wave, waveState(w))
		}
		var missing []string
		for name, r := range w.Roles {
			if r.Handle == "" {
				missing = append(missing, name)
			}
		}
		if len(missing) > 0 {
			slices.Sort(missing)
			return fail("wave %q cannot seal: no start handle for %s", wave, strings.Join(missing, ","))
		}
		w.State = "sealed"
		if err := saveDispatch(path, f); err != nil {
			return fail("%v", err)
		}
		fmt.Fprintf(stdout, "dispatch: wave %s sealed (%d roles)\n", wave, len(w.Roles))
		return 0

	case "return":
		w := getWave()
		if w == nil || (w.State != "sealed" && w.State != "complete" && !(w.State == "abandoned" && w.TerminalAt == "")) {
			return fail("wave %q is not sealed (state %s)", wave, waveState(w))
		}
		r := w.Roles[role]
		if r == nil {
			return fail("role %q not declared in wave %q", role, wave)
		}
		if r.StartedAt == "" {
			return fail("role %q needs its late host start recorded before return", role)
		}
		if w.State == "abandoned" && handle == "" {
			return fail("abandoned wave %q needs its recorded --handle to settle a retained actor", wave)
		}
		if handle != "" && handle != r.Handle {
			return fail("handle %q does not match role %q's recorded handle %q", handle, role, r.Handle)
		}
		if w.State == "complete" {
			if !r.Returned || handle == "" || r.Handle == "" || w.Claim == "" {
				return fail("completed wave %q needs a returned role, its recorded --handle, and an owned claim to reconcile", wave)
			}
			if !releaseWaveClaim(root, wave, w, stdout, stderr) {
				return 3
			}
			*recordedReturn = true
			return 0
		}
		if r.Returned {
			return fail("role %q already returned", role)
		}
		if isReviewerRole(role) && result == "" && outcome == "" {
			return fail("reviewer %q needs --result <file> or --outcome <findings|no-findings|gap>", role)
		}
		if outcome != "" && !slices.Contains([]string{"findings", "no-findings", "gap"}, outcome) {
			return fail("--outcome %q is not findings, no-findings, or gap", outcome)
		}
		note := ""
		if outcome != "" {
			note = "outcome=" + outcome
		}
		stored, created := "", false
		if result != "" {
			var err error
			if note, stored, created, err = storeReturnResult(root, slug, wave, role, w.Slices, result, outcome, stderr); err != nil {
				return fail("%v", err)
			}
		}
		if w.State == "abandoned" && w.AbandonedAt == "" {
			w.AbandonedAt = nowStamp()
		}
		r.Returned, r.ReturnedAt = true, nowStamp()
		all := true
		for _, o := range w.Roles {
			if !o.Returned {
				all = false
			}
		}
		if all {
			if w.State == "abandoned" {
				w.TerminalAt = nowStamp()
			} else {
				w.State = "complete"
			}
		}
		if err := saveDispatch(path, f); err != nil {
			if created {
				_ = os.Remove(stored) // the return is unrecorded, so a retry may store it again
			}
			return fail("%v", err)
		}
		*recordedReturn = true
		recordMetricNote(root, slug, w.Phase, "return", role, note)
		fmt.Fprintf(stdout, "dispatch: %s returned (wave %s %s)\n", role, wave, w.State)
		if all && w.State == "complete" {
			absorbWave(root, slug, w, stderr)
		}
		if all && w.Claim != "" && !releaseWaveClaim(root, wave, w, stdout, stderr) {
			return 3
		}
		if stored != "" {
			head, _, _ := strings.Cut(note, " slice=")
			fmt.Fprintf(stdout, "dispatch: stored %s (%s)\n", "packets/"+filepath.Base(stored), head)
		}
		return 0

	case "status":
		if wave == "" {
			var incomplete []string
			complete := 0
			for _, name := range sortedKeys(f.Waves) {
				w := f.Waves[name]
				if w.State == "complete" && !all {
					complete++
					continue
				}
				fmt.Fprintf(stdout, "dispatch: wave %s state=%s roles=%d\n", name, w.State, len(w.Roles))
				if w.State == "open" || w.State == "sealed" {
					incomplete = append(incomplete, name)
				}
			}
			if len(f.Waves) == 0 {
				fmt.Fprintln(stdout, "dispatch: no waves")
			}
			if complete > 0 {
				fmt.Fprintf(stdout, "dispatch: %d complete wave(s) (use --all)\n", complete)
			}
			if len(incomplete) > 0 {
				return fail("waves not complete: %s", strings.Join(incomplete, ","))
			}
			return 0
		}
		w := getWave()
		if w == nil {
			return fail("no wave %q", wave)
		}
		var pending []string
		for _, name := range sortedKeys(w.Roles) {
			r := w.Roles[name]
			mark := "declared"
			if r.Handle != "" {
				mark = "started"
			}
			if r.Returned {
				mark = "returned"
			} else {
				pending = append(pending, name)
			}
			fmt.Fprintf(stdout, "dispatch: %s %s=%s\n", wave, name, mark)
		}
		if w.State != "complete" {
			return fail("wave %q state=%s pending=%s", wave, w.State, strings.Join(pending, ","))
		}
		fmt.Fprintf(stdout, "dispatch: wave %s complete\n", wave)
		return 0

	case "abandon":
		w := getWave()
		if w == nil {
			return fail("no wave %q", wave)
		}
		if w.State == "complete" {
			return fail("wave %q is complete; a complete wave cannot be abandoned", wave)
		}
		if strings.TrimSpace(reason) == "" {
			return fail("--reason is required (non-empty, recorded in dispatch.json)")
		}
		already := w.State == "abandoned"
		w.State = "abandoned"
		w.Reason = reason
		if w.AbandonedAt == "" {
			w.AbandonedAt = nowStamp()
		}
		// A timeout or unknown outcome keeps the claim; --release is for any
		// host-confirmed terminal path without a completing return (a stop or a
		// refused launch), including a re-run once a timed-out child is confirmed.
		if claim.release {
			if w.Claim == "" {
				fmt.Fprintf(stderr, "dispatch: --release: wave %s holds no claim\n", wave)
				if w.TerminalAt == "" {
					w.TerminalAt = nowStamp()
				}
			} else if releaseWaveClaim(root, wave, w, stdout, stderr) {
				w.Claim, w.ClaimSession = "", ""
				if w.TerminalAt == "" {
					w.TerminalAt = nowStamp()
				}
			}
		}
		if err := saveDispatch(path, f); err != nil {
			return fail("%v", err)
		}
		if !already {
			recordMetricNote(root, slug, w.Phase, "abandon", "", reason)
		}
		fmt.Fprintf(stdout, "dispatch: wave %s abandoned: %s\n", wave, reason)
		return fail("wave %q is abandoned — HANDOFF REQUIRED: %s", wave, reason)
	}
	fmt.Fprint(stderr, dispatchUsage)
	return 2
}

// releaseWaveClaim releases w's claim or reconciles a verified prior release.
// Callers surface failure without undoing the recorded return or abandonment.
func releaseWaveClaim(root, wave string, w *dispatchWave, stdout, stderr io.Writer) bool {
	n, err := releaseClaim(root, w.ClaimSession, w.Claim)
	if errors.Is(err, errClaimAlreadyReleased) {
		fmt.Fprintf(stdout, "dispatch: wave %s claim %s already released\n", wave, w.Claim)
		return true
	}
	if err != nil {
		fmt.Fprintf(stderr, "dispatch: WARNING: wave %s claim not released: %v\n", wave, err)
		return false
	}
	fmt.Fprintf(stdout, "dispatch: wave %s released claim %s (%d path(s))\n", wave, w.Claim, n)
	return true
}

// maxReturnBytes bounds one stored reviewer return.
const maxReturnBytes = 1 << 20

// storeReturnResult copies a reviewer's return verbatim to
// packets/<wave>-<role>.return.md, refusing to overwrite one, and builds the
// return's metrics note: outcome, counts or head=malformed, slice, Late: line
// count, and one finding= key per Finding: row. A malformed head records
// outcome=gap, never no-findings. An explicit --outcome that disagrees with
// the head is refused before anything is written. created is false when
// result already is the stored file, so a failed save must not remove it.
func storeReturnResult(root, slug, wave, role string, sliceIDs []string, result, typed string, stderr io.Writer) (note, stored string, created bool, err error) {
	if !isReviewerRole(role) {
		return "", "", false, fmt.Errorf("--result applies to reviewer, auditor, and test-analyst roles, not %q", role)
	}
	if !devritespaths.ValidSlug(wave) || !devritespaths.ValidSlug(role) {
		return "", "", false, fmt.Errorf("--result needs a wave and role that are single path elements (wave %q, role %q)", wave, role)
	}
	raw, err := readBoundedRegularFile(result, maxReturnBytes)
	if err != nil {
		return "", "", false, fmt.Errorf("--result %s: %w", result, err)
	}
	outcome, counts, headErr := parseReturnHead(role, string(raw))
	if headErr != nil {
		outcome = "gap"
	}
	if typed != "" && typed != outcome {
		reason := "its head says " + outcome
		if headErr != nil {
			reason = "its head is malformed (" + headErr.Error() + "), which records gap"
		}
		return "", "", false, fmt.Errorf("--outcome %s disagrees with the return in %s: %s; fix the account or drop --outcome", typed, result, reason)
	}
	dir, err := devritespaths.ExistingFeatureDirChecked(root, slug)
	if err != nil {
		return "", "", false, err
	}
	if err := os.MkdirAll(filepath.Join(dir, "packets"), 0o755); err != nil {
		return "", "", false, err
	}
	stored = filepath.Join(dir, "packets", wave+"-"+role+".return.md")
	if !sameFile(stored, result) {
		out, err := os.OpenFile(stored, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- validated workspace dir and single-element names
		if errors.Is(err, fs.ErrExist) {
			return "", "", false, fmt.Errorf("%s already exists; a stored return is never overwritten", "packets/"+filepath.Base(stored))
		}
		if err != nil {
			return "", "", false, err
		}
		_, werr := out.Write(raw)
		if cerr := out.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			_ = os.Remove(stored)
			return "", "", false, werr
		}
		created = true
	}
	parts := []string{"outcome=" + outcome}
	if headErr != nil {
		parts = append(parts, "head=malformed")
		fmt.Fprintf(stderr, "dispatch: WARNING: %s return head is malformed (%v); recorded outcome=gap, never no-findings — follow the gap path in agents.md § Result admission\n", role, headErr)
	} else {
		parts = append(parts, "counts="+counts)
	}
	slice := "-"
	if len(sliceIDs) > 0 {
		slice = strings.Join(sliceIDs, "+")
	}
	keys, late := findingKeys(role, slice, string(raw))
	parts = append(parts, "slice="+slice, fmt.Sprintf("late=%d", late))
	for _, key := range keys {
		parts = append(parts, "finding="+key)
	}
	return strings.Join(parts, " "), stored, created, nil
}

// sameFile reports whether stored already is the result file (the root wrote
// the account straight to packets/), so storing it again is a no-op.
func sameFile(stored, result string) bool {
	a, err := os.Lstat(stored)
	if err != nil || !a.Mode().IsRegular() {
		return false
	}
	b, err := os.Stat(result)
	return err == nil && os.SameFile(a, b)
}

// roundKind names the capped loop a wave belongs to: build wright rounds or
// slice-bound Vet rechecks. Other waves are uncapped.
func roundKind(w *dispatchWave) string {
	switch {
	case isBuildWrightWave(w):
		return "wright"
	case strings.EqualFold(w.Phase, "vet") && len(w.Slices) > 0:
		return "vet"
	}
	return ""
}

func isBuildWrightWave(w *dispatchWave) bool {
	return strings.EqualFold(w.Phase, "build") && isWrightWave(w)
}

// isWrightWave reports whether any role of the wave, in any phase, is a wright.
func isWrightWave(w *dispatchWave) bool {
	for r := range w.Roles {
		if strings.Contains(r, "wright") {
			return true
		}
	}
	return false
}

// admitWrightRounds enforces the per-slice round cap for a new build wright
// or slice-bound Vet wave and returns the round lines to print. A slice may
// take wrightRoundsPerReview rounds of each kind per reslice review (the first
// window is free); beyond that the open needs --reslice-review naming an
// unused drift.md heading for every slice over the cap.
func admitWrightRounds(root, slug string, f *dispatchFile, w *dispatchWave, review string, stderr io.Writer) ([]string, int) {
	kind := roundKind(w)
	if kind == "" {
		if review != "" || (len(w.Slices) > 0 && !strings.EqualFold(w.Phase, "vet") && !reviewerOnlyWave(w)) {
			fmt.Fprintln(stderr, "dispatch: --reslice-review applies only to build wright waves and slice-bound vet waves; --slice also to reviewer-only waves")
			return nil, 2
		}
		// A reviewer-only wave names its slice for resolution metrics, uncapped.
		for _, id := range w.Slices {
			if !state.ValidSliceID(id) {
				fmt.Fprintf(stderr, "dispatch: %q is not a SLICE-### id\n", id)
				return nil, 2
			}
		}
		return nil, 0
	}
	if len(w.Slices) == 0 {
		fmt.Fprintln(stderr, "dispatch: a build wright wave needs --slice SLICE-### for each slice it builds")
		return nil, 2
	}
	for _, id := range w.Slices {
		if !state.ValidSliceID(id) {
			fmt.Fprintf(stderr, "dispatch: %q is not a SLICE-### id\n", id)
			return nil, 2
		}
	}
	var lines, overCap []string
	for _, id := range w.Slices {
		prior, reviews := 0, 0
		var unreturned []string
		for name, other := range f.Waves {
			// An abandoned wave spends its round once any role started.
			if (other.State == "abandoned" && !waveStarted(other)) || roundKind(other) != kind {
				continue
			}
			if containsSlice(other.Slices, id) {
				prior++
				if other.State == "open" || other.State == "sealed" {
					unreturned = append(unreturned, name)
				}
			}
			if containsSlice(other.ResliceReviewed, id) {
				reviews++
			}
		}
		round := prior + 1
		if round > wrightRoundsPerReview*(1+reviews) {
			overCap = append(overCap, id)
		}
		lines = append(lines, fmt.Sprintf("dispatch: %s %s round %d (reslice review every %d)", id, kind, round, wrightRoundsPerReview))
		if len(unreturned) > 0 {
			slices.Sort(unreturned)
			lines = append(lines, fmt.Sprintf("dispatch: WARNING: %s earlier wave(s) %s never returned; record `dispatch return` or `dispatch abandon --reason`", id, strings.Join(unreturned, ",")))
		}
	}
	if kind == "wright" {
		lines = append(lines, "dispatch: ADVISORY: wright contract reminder: name the writer-safe checks the wright runs (syntax/type/lint, unit and self-check suites, a narrow local smoke) and never forbid them; only artifact-producing, consumptive, or full canonical gates stay root-owned")
	}
	if kind == "wright" {
		if refusal := wrightFanoutRefusal(w); refusal != "" {
			fmt.Fprintln(stderr, refusal)
			return nil, 3
		}
		if refusal := widerBatchRefusal(root, slug, w.Slices); refusal != "" {
			fmt.Fprintln(stderr, refusal)
			return nil, 3
		}
	}
	if len(overCap) == 0 {
		if review != "" {
			fmt.Fprintf(stderr, "dispatch: --reslice-review given but no slice has reached its %d-round cap\n", wrightRoundsPerReview)
			return nil, 2
		}
		return lines, 0
	}
	if review == "" {
		fmt.Fprintf(stderr, "dispatch: BLOCKED: %s reached %d %s rounds; run a reslice review (acceptance-preserving split or simpler proof seam, or a drift.md entry recording why neither applies) and open a fresh wave with --reslice-review <DRIFT-ID>\n",
			strings.Join(overCap, ","), wrightRoundsPerReview, kind)
		return nil, 3
	}
	for _, other := range f.Waves {
		if other.State != "abandoned" && other.ResliceReview == review && roundKind(other) == kind {
			fmt.Fprintf(stderr, "dispatch: BLOCKED: reslice review %s already admitted another round window\n", review)
			return nil, 3
		}
	}
	drift, err := readWorkspaceArtifact(root, slug, "drift.md")
	if err != nil {
		fmt.Fprintf(stderr, "dispatch: BLOCKED: reslice review %s: %v\n", review, err)
		return nil, 3
	}
	heading := driftHeading(string(drift), review)
	for _, id := range overCap {
		if !regexp.MustCompile(`\b` + regexp.QuoteMeta(id) + `\b`).MatchString(heading) {
			fmt.Fprintf(stderr, "dispatch: BLOCKED: drift.md has no \"## %s\" heading naming %s\n", review, id)
			return nil, 3
		}
	}
	w.ResliceReview, w.ResliceReviewed = review, overCap
	return lines, 0
}

// serialRecordRe matches an evidence.md `serial: <ids> — <reason>` record
// (the reason may open with a code span, never be empty). Group 1 holds the
// ids; group 2 holds the reason.
var serialRecordRe = regexp.MustCompile("(?mi)^[ \\t]*(?:[-*][ \\t]+)?`?serial:([^\\n]*?)(?:[ \\t]*[—–]|[ \\t]+--?[ \\t])[ \\t]*([^\\s`][^\\n]*|`[^\\s`][^\\n]*)")

// A repair, an open wave, or "already started" is not a shared surface.
// Those reasons do not waive a pick unless they also name a path.
var transientSerialReasonRe = regexp.MustCompile(`(?i)\b(?:repairs?|repairing|repaired|already started|in flight|open wave|sealed wave|running lease|in the lease)\b`)
var serialSurfaceRe = regexp.MustCompile("`[^`\\n]*\\.[^`\\n]+`|(?i)\\b[\\w./-]+\\.[a-z0-9]+\\b")

func serialReasonWaives(reason string) bool {
	if transientSerialReasonRe.MatchString(reason) && !serialSurfaceRe.MatchString(reason) {
		return false
	}
	return true
}

var sliceTokenRe = regexp.MustCompile(`(?i)\bSLICE-\d+\b`)

// wrightFanoutRefusal refuses a build wright wave that names several slices
// but not one slice-wright role per slice. One role has one host handle, so
// the other slices would never start.
func wrightFanoutRefusal(w *dispatchWave) string {
	if len(w.Slices) < 2 {
		return ""
	}
	lanes := map[string]bool{}
	bare := 0
	for role := range w.Roles {
		if roleBase(role) != "slice-wright" {
			continue
		}
		lane, ok := wrightLane(role)
		if !ok {
			bare++
			continue
		}
		lanes[sliceNumber(lane)] = true
	}
	if bare > 0 || len(lanes) != len(w.Slices) {
		return fmt.Sprintf("dispatch: BLOCKED: %d slices need one `--role slice-wright.<SLICE-ID>` each so every writer gets a handle; one shared slice-wright role starts only one agent", len(w.Slices))
	}
	for _, id := range w.Slices {
		if !lanes[sliceNumber(id)] {
			return fmt.Sprintf("dispatch: BLOCKED: %s has no `--role slice-wright.%s`", id, id)
		}
	}
	return ""
}

// wrightLane is the SLICE-### suffix of a slice-wright.<SLICE-ID> role.
func wrightLane(role string) (string, bool) {
	base, lane, ok := strings.Cut(strings.TrimPrefix(role, "devrites-"), ".")
	if !ok || base != "slice-wright" || !state.ValidSliceID(lane) {
		return "", false
	}
	return lane, true
}

// widerBatchRefusal refuses an AFK build wright wave when
// `parallel select --from-plan` still picks slices this wave does not start
// and evidence.md has no `serial:` record for each. A repair round or a
// running lease slice does not waive those picks. HITL runs and selection
// errors are never refused: the check widens the batch, it never stops a
// wave that already starts every remaining pick.
func widerBatchRefusal(root, slug string, wave []string) string {
	mode, modeErr := autocompleteMode(root)
	if modeErr != nil {
		return fmt.Sprintf("dispatch: BLOCKED: %v", modeErr)
	}
	if mode {
		return ""
	}
	capN := min(afkMaxParallel(root), parallel.MaxParallelSlices)
	if capN < 2 {
		return ""
	}
	_, batch, err := planBatch(root, slug, capN)
	if err != nil || len(batch) == 0 {
		return ""
	}
	var recorded []string
	if raw, err := readWorkspaceArtifact(root, slug, "evidence.md"); err == nil {
		if visible, err := markdowntext.Structural(raw); err == nil {
			raw = visible
		}
		for _, m := range serialRecordRe.FindAllStringSubmatch(string(raw), -1) {
			if len(m) < 3 || !serialReasonWaives(m[2]) {
				continue
			}
			recorded = append(recorded, sliceTokenRe.FindAllString(m[1], -1)...)
		}
	}
	var missing []string
	for _, id := range batch {
		if !containsSlice(wave, id) && !containsSlice(recorded, id) {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		return ""
	}
	return fmt.Sprintf("dispatch: BLOCKED: AFK max_parallel %d: `%s` picks %s, wider than this wave (%s); start those picks (`parallel create`, or `parallel add` while a lease runs) and dispatch them, or record `serial: %s — <shared surface or reason>` in evidence.md",
		capN, planSelectCommand(filepath.Dir(root), slug, capN), strings.Join(batch, ","), strings.Join(wave, ","), strings.Join(missing, ","))
}

// reviewerOnlyWave reports whether every role in w is a reviewer role.
func reviewerOnlyWave(w *dispatchWave) bool {
	for r := range w.Roles {
		if !isReviewerRole(r) {
			return false
		}
	}
	return len(w.Roles) > 0
}

// containsSlice reports whether ids names the same slice as id, ignoring
// zero padding (SLICE-1 == SLICE-001) so a respelling cannot reset the cap.
func containsSlice(ids []string, id string) bool {
	return slices.ContainsFunc(ids, func(other string) bool {
		return sliceNumber(other) == sliceNumber(id)
	})
}

func sliceNumber(id string) string {
	return strings.TrimLeft(strings.TrimPrefix(id, "SLICE-"), "0")
}

// driftHeading returns the drift.md level-2 heading line for id, or "".
func driftHeading(drift, id string) string {
	re := regexp.MustCompile(`(?m)^## ` + regexp.QuoteMeta(id) + `\b.*$`)
	return re.FindString(drift)
}

// InflightWave is a dispatch wave whose agents have not all returned.
type InflightWave struct {
	Wave    string   `json:"wave"`
	Phase   string   `json:"phase"`
	State   string   `json:"state"`
	Pending []string `json:"pending"`
	Slices  []string `json:"slices,omitempty"`
}

// inflightWaves lists open or sealed waves with the roles still awaiting a
// return, sorted by wave name.
func inflightWaves(f *dispatchFile) []InflightWave {
	var out []InflightWave
	for name, w := range f.Waves {
		if w.State != "open" && w.State != "sealed" {
			continue
		}
		var pending []string
		for role, r := range w.Roles {
			if !r.Returned {
				pending = append(pending, role)
			}
		}
		slices.Sort(pending)
		out = append(out, InflightWave{Wave: name, Phase: w.Phase, State: w.State, Pending: pending, Slices: w.Slices})
	}
	slices.SortFunc(out, func(a, b InflightWave) int { return cmp.Compare(a.Wave, b.Wave) })
	return out
}

func waveState(w *dispatchWave) string {
	if w == nil {
		return "absent"
	}
	return w.State
}
