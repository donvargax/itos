package plan

import (
	"regexp"

	"github.com/donvargax/itos/v8/internal/check"
	"github.com/donvargax/itos/v8/internal/config"
	"github.com/donvargax/itos/v8/internal/ledger"
	"github.com/donvargax/itos/v8/internal/tests"
	"github.com/donvargax/itos/v8/internal/value"
)

// Action is what a run does with a task check.
type Action string

const (
	// Run runs the check as itself.
	Run Action = "run"
	// Merged is a check whose tests are in the run's one run of their kind.
	Merged Action = "merged"
	// Covered is a check one of the run's steps has done.
	Covered Action = "covered"
	// Nightly is a check a push leaves out (ci.nightly_only).
	Nightly Action = "nightly"
	// Pending is a named task's after: push check in a push: it runs after
	// the push, by itos task and itos work done, never in the push's run.
	Pending Action = "pending"
)

// Step is one step of a run: its command, its cost, and Tests, the kind when
// it is the run's one run of named tests (a selection's command in a push,
// the kind's whole run in the nightly). Proof is the code proof of the range
// (slice 106, issue #28): the config's proof.code.check with {base} the
// range's start, a step the driver runs through internal/proof, so its
// answer is read as a provider's and its problems named, not as a step's own
// exit code.
type Step struct {
	check.Costed
	Command string
	Tests   string
	Proof   bool
	// Evidence is the declaration that opts a run: step in to evidence
	// records; nil for a step that did not.
	Evidence *config.Evidence
	// own is the step's own cost:, "" when it gives none.
	own string
}

// Check is one task check of a run: the check with its task (whose title a
// failure names), its place in done_when and its cost, and what the run does
// with it: Kind is the kind it is merged into, CoveredBy the step that did
// it.
type Check struct {
	check.CostedCheck
	Action    Action
	Kind      string
	CoveredBy string
}

// Item is one item of a run's order: a step or a check, the other nil.
type Item struct {
	Step  *Step
	Check *Check
}

// Trust is a range CI trusts a merged pull request's green head for (slice
// 188): the pull request's address, its head's full SHA, the head's CI run's
// address, and Line, the line that says so, which ci plan and ci run print.
type Trust struct {
	PullRequest string `json:"pull_request"`
	Head        string `json:"head"`
	Run         string `json:"run"`
	Line        string `json:"-"`
}

// Plan is what a run does.
type Plan struct {
	// Prose is whether only prose changed: the prose steps run, and the named
	// tasks' static and prose: true checks.
	Prose bool
	// Order is everything the run does, in the order it does it.
	Order []Item
	// Steps are the steps' commands, in the order they run.
	Steps []string
	// Tasks are the tasks whose checks the plan holds: the named ones that
	// are started, in ledger order; none for the nightly.
	Tasks []string
	// Checks are the checks of Order, in their tasks' order.
	Checks []*Check
	// LeftOut are the named tasks' checks a prose-only range does not run.
	LeftOut []*Check
	// Unknown are the task IDs a footer names that no task file has, in the
	// footers' order.
	Unknown []string
	// NotStarted are the named tasks whose work item is in
	// ci.wait_on_status: their checks wait.
	NotStarted []string
	// Ends are the ends of the range the run is for, filled into its steps
	// and given to them and its checks as ITOS_FROM and ITOS_TO.
	Ends Ends
	// ProofOmitted is the line that says why a configured code proof is not a
	// step of this push's plan; "" when it is one, or none is configured.
	ProofOmitted string
	// Trusted is the trust that made the plan a prose-only one for a range of
	// a merged pull request's commits; nil for any other plan.
	Trusted *Trust
	// Note is the line that says a merged pull request's head was not
	// trusted, and why; "" when none counted or it was trusted.
	Note string
	// Jobs are the jobs of the CI workflow ci.jobs declares, each with
	// whether the plan's range runs it (slice 202); none when it declares
	// none.
	Jobs []JobRun
}

// stepOf is a CI step as the run takes it (ci-scope.ts's stepOf): a command
// written as text, a command with its cost, or a kind's whole run, its tests
// the kind.
func stepOf(cfg *config.Loaded, s config.Step) Step {
	var step Step
	if s.Cost != nil && s.Text == nil {
		step.own = *s.Cost
	}
	switch {
	case s.Text != nil:
		step.Command = *s.Text
	case s.Tests != nil:
		step.Tests = *s.Tests
		if k, ok := cfg.Tests.Get(*s.Tests); ok && k.Run.Whole != nil {
			step.Command = *k.Run.Whole
		}
	case s.Run != nil:
		step.Command = *s.Run
		step.Evidence = s.Evidence
	}
	return step.costed(cfg)
}

// costed is the step with its cost: its own cost:, else the patterns'.
func (s Step) costed(cfg *config.Loaded) Step {
	s.Costed = check.CostOf(cfg, s.Command, s.own)
	return s
}

// ciSteps are ci.steps as the run takes them; a config error without a ci
// section, or with one that has no steps: a ci section may hold only the
// range or the watch, which other commands read, but the plan is its steps.
func ciSteps(cfg *config.Loaded) ([]Step, error) {
	for _, key := range []string{"ci", "ci.steps"} {
		if err := cfg.Section(key); err != nil {
			return nil, err
		}
	}
	steps := make([]Step, len(cfg.CI.Steps))
	for i, s := range cfg.CI.Steps {
		steps[i] = stepOf(cfg, s)
	}
	return steps, nil
}

// TestsKind is the kind of named tests ci.steps' `tests:` step runs, which a
// push narrows to a selection; "" when no step runs named tests.
func TestsKind(cfg *config.Loaded) (string, error) {
	steps, err := ciSteps(cfg)
	if err != nil {
		return "", err
	}
	return kindOf(steps), nil
}

// kindOf is the kind of named tests the first of steps that runs them runs;
// "" when none does.
func kindOf(steps []Step) string {
	for _, s := range steps {
		if s.Tests != "" {
			return s.Tests
		}
	}
	return ""
}

// Smoke is the smoke set of the kind CI's `tests:` step runs, without the
// tag prefix, in the working tree or with at at that commit; none when no
// step runs named tests, so a CI without them needs no kind and no smoke
// set.
func Smoke(cfg *config.Loaded, at string) ([]string, error) {
	kind, err := TestsKind(cfg)
	if err != nil || kind == "" {
		return []string{}, err
	}
	smoke, err := tests.LoadSmokeAt(cfg, kind, at)
	if err != nil {
		return nil, err
	}
	k, _ := tests.KindOf(cfg, kind)
	return tests.SmokeIDs(k, smoke), nil
}

// Input is what a plan is made from.
type Input struct {
	// Prose is whether only prose changed.
	Prose bool
	// Known is whether the range was read; false runs every test.
	Known bool
	// Scenarios are the kind's test IDs the range's footers name.
	Scenarios []string
	// Tasks are the tasks the range's ledger footers name.
	Tasks []ledger.Task
	// Smoke is the kind's smoke set, without the tag prefix.
	Smoke []string
	// Proof is the range's code proof as a step, when the config has a
	// proof.code and the range touches proof.code.paths (For); nil with no
	// proof.code, a range that touches none of its paths, or a range with no
	// start to judge from. It is a static step, before the run of named
	// tests.
	Proof *Step
}

// checksOf are tasks' checks with their costs, in order; an error for a task
// whose checks cannot be read.
func checksOf(cfg *config.Loaded, tasks []ledger.Task) ([]*Check, error) {
	var checks []*Check
	for _, t := range tasks {
		if t.Err != nil {
			return nil, t.Err
		}
		for _, c := range check.CostedChecks(cfg, t) {
			checks = append(checks, &Check{CostedCheck: c, Action: Run})
		}
	}
	return checks, nil
}

// merging is a check the kind reads as one of its runs, with its selection.
type merging struct {
	check     *Check
	selection tests.Selection
}

// runsOfKind are the checks with a run: command that are runs of the kind,
// each with its selection.
func runsOfKind(cfg *config.Loaded, checks []*Check, kind string, smoke []string) ([]merging, error) {
	var found []merging
	for _, c := range checks {
		if c.Action != Run || c.Check.Run == nil {
			continue
		}
		selection, ok, err := tests.Recognize(cfg, kind, *c.Check.Run, smoke)
		if err != nil {
			return nil, err
		}
		if ok {
			found = append(found, merging{c, selection})
		}
	}
	return found, nil
}

// coveredBy is the step that has done what a command does: the same
// command, its whitespace collapsed, or the step of the first ci.covers rule
// that is one of the run's steps and whose pattern matches one of the
// command's readings, so one written for itos covers a check that calls
// hooks.bin.
func coveredBy(cfg *config.Loaded, command string, steps []string) (string, error) {
	c := config.Normal(command)
	if value.Includes(steps, c) {
		return c, nil
	}
	var forms []string
	for _, r := range cfg.Readings(command) {
		forms = append(forms, config.Normal(r))
	}
	for _, rule := range cfg.CI.Covers {
		if !value.Includes(steps, rule.By) {
			continue
		}
		matches, err := regexp.Compile(rule.Matches)
		if err != nil {
			return "", err
		}
		for _, form := range forms {
			if matches.MatchString(form) {
				return rule.By, nil
			}
		}
	}
	return "", nil
}

// leftToNightly is whether ci.nightly_only lists a command, an entry written
// for itos naming a check that calls hooks.bin too.
func leftToNightly(cfg *config.Loaded, command string) bool {
	for _, r := range cfg.Readings(command) {
		if value.Includes(cfg.CI.NightlyOnly, config.Normal(r)) {
			return true
		}
	}
	return false
}

// markDone gives each check with a run: command that the run would run the
// step that did it, or leaves it out when ci.nightly_only lists it.
func markDone(cfg *config.Loaded, checks []*Check, steps []string) error {
	for _, c := range checks {
		if c.Action != Run || c.Check.Run == nil {
			continue
		}
		by, err := coveredBy(cfg, *c.Check.Run, steps)
		if err != nil {
			return err
		}
		switch {
		case by != "":
			c.Action, c.CoveredBy = Covered, by
		case leftToNightly(cfg, *c.Check.Run):
			c.Action = Nightly
		}
	}
	return nil
}

// inCostOrder is the static steps, the static checks, the other steps (the
// unit tests, the build, the audit, the run of named tests), then the
// checks that may need any of them.
func inCostOrder(steps []Step, checks []*Check) []Item {
	order := []Item{}
	for _, static := range []bool{true, false} {
		for i := range steps {
			if (steps[i].Cost == check.Static) == static {
				order = append(order, Item{Step: &steps[i]})
			}
		}
		for _, c := range checks {
			if (c.Cost == check.Static) == static {
				order = append(order, Item{Check: c})
			}
		}
	}
	return order
}

// beforeTests is the steps with the one added just before the run of named
// tests, the last of them when the run has none: the code proof reads
// results, so it runs before the tests whose recording it may judge, and
// after the steps that lint what it judges (slice 106).
func beforeTests(steps []Step, proof Step) []Step {
	at := len(steps)
	for i, s := range steps {
		if s.Tests != "" {
			at = i
			break
		}
	}
	out := make([]Step, 0, len(steps)+1)
	out = append(out, steps[:at]...)
	out = append(out, proof)
	return append(out, steps[at:]...)
}

// asWritten is the steps as written, then the checks in their tasks' order
// (ci.keep_step_order).
func asWritten(steps []Step, checks []*Check) []Item {
	order := []Item{}
	for i := range steps {
		order = append(order, Item{Step: &steps[i]})
	}
	for _, c := range checks {
		order = append(order, Item{Check: c})
	}
	return order
}

// runsOnProse is whether a prose-only range still runs a check: one that
// takes seconds, or one whose result prose can change.
func runsOnProse(c *Check) bool { return c.Cost == check.Static || c.Check.Prose }

// commands are steps' commands.
func commands(steps []Step) []string {
	list := make([]string, len(steps))
	for i, s := range steps {
		list[i] = s.Command
	}
	return list
}

// Make is the plan for an input (ci-plan.ts's ciPlan).
func Make(cfg *config.Loaded, in Input) (*Plan, error) {
	named, err := checksOf(cfg, in.Tasks)
	if err != nil {
		return nil, err
	}
	p := &Plan{Prose: in.Prose, Tasks: []string{}, Checks: []*Check{}, LeftOut: []*Check{}, Unknown: []string{}, NotStarted: []string{}}
	for _, t := range in.Tasks {
		p.Tasks = append(p.Tasks, t.ID)
	}
	for _, c := range named {
		if !in.Prose || runsOnProse(c) {
			p.Checks = append(p.Checks, c)
		} else {
			p.LeftOut = append(p.LeftOut, c)
		}
	}
	// An after: push check waits for the push whatever else would take it.
	for _, c := range p.Checks {
		if c.Check.Pushed() {
			c.Action = Pending
		}
	}
	configured, err := ciSteps(cfg)
	if err != nil {
		return nil, err
	}
	kind := kindOf(configured)
	var merge []merging
	testsRun, haveRun := "", false
	if kind != "" {
		if merge, err = runsOfKind(cfg, p.Checks, kind, in.Smoke); err != nil {
			return nil, err
		}
		// The run's own selection: the smoke set and the named tests, every
		// test for a range it cannot read, none for prose.
		var selections []tests.Selection
		if !in.Prose {
			if in.Known {
				selections = append(selections, tests.IDs(append(append([]string{}, in.Smoke...), in.Scenarios...)...))
				// Keep the snapshot's IDs while also selecting ID-less smoke
				// scenarios by the configured tag. For a file set this adds no IDs.
				selections = append(selections, tests.SmokeSelection(cfg.Tests.Values[kind], nil))
			} else {
				selections = append(selections, tests.Whole())
			}
		}
		for _, m := range merge {
			selections = append(selections, m.selection)
		}
		if testsRun, haveRun, err = tests.CommandFor(cfg, kind, selections); err != nil {
			return nil, err
		}
	}
	// A check is merged only into a run that happens: with nothing selected
	// (an empty smoke set, a range that names no test) it runs as itself.
	if haveRun {
		for _, m := range merge {
			m.check.Action, m.check.Kind = Merged, kind
		}
	}
	// The kind's run takes the merged selection's command, and keeps its
	// cost class as written; a prose range runs the prose steps instead.
	if in.Prose {
		configured = nil
		if cfg.CI.Prose != nil {
			for _, command := range cfg.CI.Prose.Steps {
				configured = append(configured, Step{Command: command})
			}
		}
	}
	var runs []Step
	for _, s := range configured {
		if s.Tests == "" {
			runs = append(runs, s)
		} else if haveRun {
			s.Command = testsRun
			runs = append(runs, s)
		}
	}
	if in.Prose && haveRun {
		runs = append(runs, Step{Command: testsRun, Tests: kind})
	}
	// The code proof runs among the static steps, before the run of named
	// tests (slice 106, issue #28).
	if in.Proof != nil {
		proof := *in.Proof
		proof.own = string(check.Static)
		runs = beforeTests(runs, proof.costed(cfg))
	}
	for i := range runs {
		runs[i] = runs[i].costed(cfg)
	}
	p.Steps = commands(runs)
	if err := markDone(cfg, p.Checks, p.Steps); err != nil {
		return nil, err
	}
	if cfg.CI.KeepStepOrder {
		p.Order = asWritten(runs, p.Checks)
	} else {
		p.Order = inCostOrder(runs, p.Checks)
	}
	return p, nil
}

// NamedTests is the plan cut to its run of named tests (ci run --tests,
// slice 132): the steps whose Tests names a kind, as the plan merged them,
// and nothing else, so no other step, no task check (one merged into the run
// is in its selection already), no code proof and no preamble. Its Order is
// empty when the plan has no such run: no tests: step, or nothing selected.
// The ends stay the plan's.
func (p *Plan) NamedTests() *Plan {
	cut := &Plan{Order: []Item{}, Steps: []string{}, Tasks: []string{}, Checks: []*Check{}, LeftOut: []*Check{}, Unknown: []string{}, NotStarted: []string{}, Ends: p.Ends}
	for _, item := range p.Order {
		if item.Step != nil && item.Step.Tests != "" {
			cut.Order = append(cut.Order, item)
			cut.Steps = append(cut.Steps, item.Step.Command)
		}
	}
	return cut
}

// nightlyPlan is the nightly's plan: its steps in the order written. It runs
// no task's checks: a task's checks are its own progress and leave the ledger
// when work done closes it (ADR-0043), and config check refuses the step that
// ran the done tasks' (slice 107).
func nightlyPlan(cfg *config.Loaded) *Plan {
	p := &Plan{Order: []Item{}, Steps: []string{}, Tasks: []string{}, Checks: []*Check{}, LeftOut: []*Check{}, Unknown: []string{}, NotStarted: []string{}}
	if cfg.CI.Nightly == nil {
		return p
	}
	for _, s := range cfg.CI.Nightly.Steps {
		step := stepOf(cfg, s)
		p.Steps = append(p.Steps, step.Command)
		p.Order = append(p.Order, Item{Step: &step})
	}
	return p
}

// ForNightly is the nightly's plan; its range is every commit up to HEAD.
func ForNightly(cfg *config.Loaded) *Plan {
	p := nightlyPlan(cfg)
	p.fill(EndsOf(cfg, "", "HEAD"))
	p.Jobs, _ = jobsOf(cfg, true, nil)
	return p
}
