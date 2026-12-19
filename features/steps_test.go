// The steps. itos is a black box here: each scenario builds a scratch git
// repository in a temporary folder, runs the binary ITOS_BIN names
// (tools/bin/itos by default, the Go binary built from cmd/itos, relative to
// the repository's root) in it, and reads its exit code and output. Nothing here imports or reads itos's code,
// so the same steps judge any implementation of it.
package features

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/cucumber/godog"

	"github.com/donvargax/itos/v8/internal/git"
)

// One scenario's state.
type world struct {
	outsideShard      bool   // the scenario is another shard's, and is skipped (shard_test.go)
	root              string // the itos checkout: where go.mod is
	bin               string // the itos binary under test
	dir               string // the scratch repository, or the clone of it itos runs in
	origin            string // the scratch repository a clone was made of, if one was
	support           string // files the scenario needs outside the repository
	coverDir          string // the GOCOVERDIR of every command, with ITOS_CC_TEST_COVERDIR set (cover_test.go)
	config            scratchConfig
	commits           []string          // the scratch repository's commits, oldest first
	workCommits       map[string]string // queue-removal commits saved by name
	queueIDs          []string
	queueCommitCount  int
	queueSavedHead    string
	queueSavedFiles   map[string]string
	scenarioFiles     map[string]string    // each scenario ID written, to its feature file
	ledger            []ledgerTask         // the tasks of the ledger's one file (ledgerPath), in order
	dataDir           string               // where itos's config and data are written: the root, or the git folder (stealth)
	linked            string               // the linked worktree of the scratch repository, when the scenario adds one
	watchURL          string               // the address of the watched run
	registryLines     []string             // the registry's items, one line each, as the work steps wrote them
	registryQueue     []string             // the registry's queue, as a work step wrote it, nil for none
	registryText      string               // the registry's text as the work steps last wrote it
	noGh              bool                 // the PATH has no gh
	messageFile       string               // the message file's text, as a step wrote it
	atOnce            []atOnceRun          // the runs of one command started together, as allAtOnce ran them
	atOnceWords       []string             // the notes or ideas those runs added, in order
	threadsBefore     string               // the threads file's text, as a step wrote it
	promotion         *promotionFixture    // the task-promotion fixture, when a step wrote one (promote_test.go)
	evidenceKey       string               // the evidence key a --json run named, which a step kept (evidence_test.go)
	evidenceStore     *evidenceFixture     // what the fixture holds of the evidence store (evidence_store_test.go)
	proofSummary      *proofSummaryFixture // how itos is invoked in the proof summary feature (ci_proof_summary_test.go)
	ffBefore, ffAfter string               // the clone's main before and after its last fast-forward (workdonepr_test.go)
	configAt          string               // where the scratch config is written instead of the root's itos.yaml, when ITOS_CONFIG names it (ci_jobs_test.go)
	revisions         map[string]string    // the revisions itos next printed, saved by name (next_test.go)
	briefSaved        map[string]string    // stdout, or one JSON value, saved under a name by the brief steps (brief_test.go)
	attemptRefs       *attemptRefs         // the refs of the clone and of the remote, saved for comparison (attempt_test.go)

	exit           int
	stdout, stderr string
	lastCommand    string
	initShim       *initShimFixture
	hardLinked     *hardLinkFixture // the file the hard-link steps linked to (shim_test.go)
	snapFixture    *snapshotFixture

	releases  *releaseServer // the release server, when the scenario starts one
	github    *fakeGitHub    // the fake GitHub ci.range and ci.watch ask, when the scenario starts one
	vars      []string       // variables the scenario sets in itos's environment, NAME=value
	ranMark   int            // the fake itos runs recorded before the last run of itos began
	askedMark int            // the requests the release server had before the last run of itos began
	// The config's text before the last run of itos began, nil when there was
	// none.
	configBefore []byte
	// Whether each run of itos records the folder first (init.feature's "no
	// file changed since the last run"), and what it recorded last.
	snapshotRuns bool
	filesBefore  map[string]string
}

// What a scenario sets in the scratch repository's itos.yaml.
type scratchConfig struct {
	headerLintCommand string            // the header lint delegated to this command
	headerLintBuiltin bool              // the header lint itos's own (use: builtin)
	since             string            // commits.since
	rangeCheck        bool              // a range check that records where its range starts
	moves             *moves            // the kind's range check is the built-in moves rule
	adapter           *commandAdapter   // the kind's adapter is a command (moves_command_test.go)
	commandKind       *commandKind      // a second kind of tests, behind a command adapter
	kindIDs           map[string]string // tests.<kind>.id by kind, when a scenario sets one
	recordingShell    bool              // shell is the recording shell
	ciSteps           []string          // ci.steps
	ciStepsYAML       []string          // ci.steps as YAML lines, in place of ciSteps (evidence_test.go)
	nightlySteps      []string          // ci.nightly.steps
	ciWatchOnly       string            // the workflow of a github ci.watch, the ci section's one key, when set
	ciTests           string            // a kind of named tests, with run and recognize templates, run by the last of ci.steps
	runSelect         string            // the scenario kind's run.select, when ciTests gives it none
	smokeRuns         []string          // commands the kind of ciTests recognizes as its smoke run
	stopAtFirst       *bool             // ci.stop_at_first_failure
	keepStepOrder     *bool             // ci.keep_step_order
	costStatic        []string          // ci.cost.static
	keepWrittenOrder  *bool             // ci.cost.keep_written_order
	covers            []cover           // ci.covers
	nightlyOnly       []string          // ci.nightly_only
	registry          string            // work.registry
	taskChecks        *bool             // hooks.commit_msg.task_checks
	checkTimeout      int               // hooks.commit_msg.check_timeout, when above 0
	statuses          []string          // work.statuses
	workTags          []string          // work.tags, when set
	groupsKey         string            // work.groups_key
	noPeople          bool              // the config names no people file (no work.people)
	noWork            bool              // the config has no work section, only work's defaults
	smoke             bool              // tests.scenario has a smoke set, features/smoke.yaml
	scenarios         bool              // the config has the kind tests.scenario, reading features/
	scenarioRoot      string            // tests.scenario.root, features when empty
	smokeEveryFile    *bool             // tests.scenario.smoke.every_file
	smokeConfig       string            // smoke mapping in place of the file form (smoke_tag_test.go)
	scenarioWipTag    string            // the Gherkin kind's configured wip_tag
	noTagPrefix       bool              // the kind written without tag_prefix
	hooksBin          string            // hooks.bin
	prePushRecord     bool              // hooks.pre_push's commands record that they ran
	prePushCommit     string            // hooks.pre_push's command, one that commits in the clone
	prePushBases      bool              // hooks.pre_push's commands record which of them ran, and per_base's base
	watch             *watchConfig      // ci.watch
	rangeGitHub       string            // ci.range.github's workflow, with ci.range's provider github, when set
	ledgerFooter      string            // the key of the footer whose source is the ledger; Task when empty
	textFooter        *textFooter       // a footer of free text
	itemFooter        bool              // an Item footer of registry items, in place of the ledger footer for test, docs and chore
	featMustTouch     string            // commits.scopes.feat.must_touch, one glob, when set
	choreNeverExcept  *[2]string        // commits.scopes.chore's never and except, one glob each, when set
	ledgerFiles       string            // ledger.files; tasks/phase-{group}.yaml when empty
	noLedgerID        bool              // the config writes no ledger.id
	prosePaths        string            // ci.prose.paths, one glob
	proseSteps        string            // ci.prose.steps, one command
	pin               *[2]string        // pin.version and pin.checksums
	schemaLine        string            // the config's first line, a yaml-language-server schema line, when set
	comments          []string          // comment lines written after the pin's line
	proof             *proofConfig      // proof.code (proof_test.go)
	settings          []setting
	extraYAML         []string // top-level YAML a step adds after every other key (pushmode_test.go)
}

// The built-in moves rule as the kind's range check: its name (moves when
// empty), the types it leaves alone, the renames it allows, each an ID and
// its new name, and its code, the paths of the code under test.
type moves struct {
	name        string
	exceptTypes []string
	renames     [][2]string
	code        []string
	ignoredTags []string
}

// A kind of tests beside the scenario kind, behind a command adapter: its
// name, the wip_tag written on it, its adapter's command, true (which lists
// nothing) when empty, and its supports_at, left out when nil.
type commandKind struct {
	name, wipTag, command string
	supportsAt            *bool
}

// A footer of free text (source: text): its key, the types it is required
// for, and the commit after which it is required (its since), when one.
type textFooter struct {
	key   string
	types []string
	since string
}

// One ci.covers rule: the step that has done what a check matching the
// pattern does.
type cover struct{ by, matches string }

// One task of the scratch ledger: its ID, its checks, each written as YAML,
// and its why ("" for none).
type ledgerTask struct {
	id     string
	checks []string
	why    string
}

// One key the scenario sets by its dotted path, to a string. A key under
// ledger or commits goes into that section; any other starts a section of its
// own, so it may not be one the config already writes.
// setting is a key path the scenario sets; flow writes its section's key
// below the config's section as one flow mapping, and yaml writes the value
// as YAML ([] an empty list, .nan a number) rather than as a quoted string.
type setting struct {
	key, value string
	flow, yaml bool
}

// written is the setting's value as the config's text holds it.
func (s setting) written() string {
	if s.yaml {
		return s.value
	}
	return fmt.Sprintf("%q", s.value)
}

func initializeScenario(sc *godog.ScenarioContext) {
	w := &world{}
	initializeSmokeTag(sc, w)
	clock := timeScenario(sc)
	defer clock.end(sc)
	sc.Before(func(ctx context.Context, s *godog.Scenario) (context.Context, error) {
		if !inShard(s) {
			w.outsideShard = true
			return ctx, godog.ErrSkip
		}
		return ctx, timed("(the scenario's set-up)", func() error { return w.setUp(s) })
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, err error) (context.Context, error) {
		if w.outsideShard {
			return ctx, err
		}
		_ = timed("(the scenario's clean-up)", func() error {
			w.stopReleaseServer()
			os.RemoveAll(w.dir)
			os.RemoveAll(w.support)
			if w.origin != "" {
				os.RemoveAll(w.origin)
			}
			return nil
		})
		return ctx, err
	})

	sc.Step(`^a repository made from a template, its first commit "([^"]*)"$`, w.templateRepository)
	sc.Step(`^the commit "([^"]*)" on top of it$`, w.commitOnTop)
	sc.Step(`^the commit `+goQuoted+` on top of it, its backslash escapes read as Go's$`, func(message string) error {
		message, err := goEscapes(message)
		if err != nil {
			return err
		}
		return w.commitOnTop(message)
	})
	sc.Step(`^a repository whose ledger has the task "([^"]*)"$`, func(task string) error {
		return w.repositoryWithTask(task)
	})
	sc.Step(`^a repository whose ledger has the tasks "([^"]*)" and "([^"]*)"$`, func(a, b string) error {
		return w.repositoryWithTask(a, b)
	})
	sc.Step(`^a change to "([^"]*)" is staged$`, w.stageChange)
	sc.Step(`^the ledger folder is missing$`, w.ledgerFolderMissing)
	sc.Step(`^the header lint is commitlint's conventional config$`, w.conventionalHeaderLint)
	sc.Step(`^commits\.since names the first commit$`, w.sinceFirstCommit)
	sc.Step(`^commits\.since is "([^"]*)"$`, w.sinceIs)
	sc.Step(`^itos runs in a clone of the repository one commit deep$`, w.shallowClone)
	sc.Step(`^a range check that records where its range starts$`, w.recordingRangeCheck)
	sc.Step(`^the config's shell is the recording shell$`, w.recordingShell)
	sc.Step(`^the task "([^"]*)" has the check "([^"]*)"$`, w.taskHasCheck)
	sc.Step(`^the task "([^"]*)" has the check "([^"]*)", then the check "([^"]*)"$`, w.taskHasTwoChecks)
	sc.Step(`^the task "([^"]*)" has the committed check "([^"]*)"$`, w.taskHasCommittedCheck)
	sc.Step(`^the CI steps are "([^"]*)"$`, func(step string) error { return w.ciStepsAre(step) })
	sc.Step(`^the CI steps are "([^"]*)", then "([^"]*)"$`, func(first, second string) error { return w.ciStepsAre(first, second) })
	sc.Step(`^the config's ci section holds only a github watch of "([^"]*)"$`, func(workflow string) error {
		w.config.ciWatchOnly = workflow
		return w.writeConfig()
	})
	sc.Step(`^the config has no work section$`, func() error {
		w.config.noWork = true
		return w.writeConfig()
	})
	sc.Step(`^the CI steps run the named tests of the kind "([^"]*)"$`, w.ciStepsRunTests)
	sc.Step(`^the smoke set is empty$`, w.emptySmokeSet)
	sc.Step(`^the kind "([^"]*)" recognizes "([^"]*)" as its smoke run$`, w.recognizesSmokeRun)
	sc.Step(`^the task "([^"]*)" has a check that runs the scenario "([^"]*)"$`, func(task, id string) error {
		return w.taskHasCheck(task, "run-scenarios "+id)
	})
	sc.Step(`^the commit "([^"]*)" naming the task "([^"]*)" on top of it$`, func(message, task string) error {
		return w.commitOnTop(message + "\n\nTask: " + task + "\n")
	})
	sc.Step(`^the commit "([^"]*)" naming the task "([^"]*)" in the footer "([^"]*)" on top of it$`, func(message, task, key string) error {
		return w.commitOnTop(message + "\n\n" + key + ": " + task + "\n")
	})
	sc.Step(`^the commit "([^"]*)" touching only "([^"]*)" on top of it$`, w.commitTouchingOnly)
	sc.Step(`^"([^"]*)" is committed$`, w.fileCommitted)
	sc.Step(`^"([^"]*)" is in the first commit$`, w.fileInFirstCommit)
	sc.Step(`^"([^"]*)" is staged renamed to "([^"]*)"$`, w.stageRename)
	sc.Step(`^"([^"]*)" is staged as a symlink$`, w.stageSymlink)
	sc.Step(`^the commit "([^"]*)" renaming "([^"]*)" to "([^"]*)" on top of it$`, w.commitRenaming)
	sc.Step(`^a merge commit "([^"]*)" on top of it, with a change of its own to "([^"]*)"$`, w.mergeCommit)
	sc.Step(`^a merge commit "([^"]*)" on top of it, with no change of its own$`, func(message string) error {
		return w.mergeCommit(message, "")
	})
	sc.Step(`^the commit "([^"]*)" naming the task "([^"]*)"$`, func(message, task string) error {
		return w.commitOnTop(message + "\n\nTask: " + task + "\n")
	})
	sc.Step(`^the commit "([^"]*)" naming the task "([^"]*)" with the footer "([^"]*)"$`, func(message, task, footer string) error {
		return w.commitOnTop(message + "\n\nTask: " + task + "\n" + footer + "\n")
	})
	sc.Step(`^the commit "([^"]*)" naming the task "([^"]*)" with the footer `+goQuoted+`, its backslash escapes read as Go's$`,
		func(message, task, footer string) error {
			footer, err := goEscapes(footer)
			if err != nil {
				return err
			}
			return w.commitOnTop(message + "\n\nTask: " + task + "\n" + footer + "\n")
		})
	sc.Step(`^the config requires an? "([^"]*)" footer of free text for "([^"]*)"$`, w.requiresTextFooter)
	sc.Step(`^the config has an Item footer of registry items, taken in place of Task for test, docs and chore$`, func() error {
		w.config.itemFooter = true
		return w.writeConfig()
	})
	sc.Step(`^the config's feat commits must touch "([^"]*)"$`, func(glob string) error {
		w.config.featMustTouch = glob
		return w.writeConfig()
	})
	sc.Step(`^the config's chore commits may never touch "([^"]*)" except "([^"]*)"$`, func(never, except string) error {
		w.config.choreNeverExcept = &[2]string{never, except}
		return w.writeConfig()
	})
	sc.Step(`^the "([^"]*)" footer is required only after HEAD$`, w.textFooterSinceHead)
	sc.Step(`^the ledger footer is called "([^"]*)"$`, w.ledgerFooterIs)
	sc.Step(`^the ledger's files are "([^"]*)"$`, w.ledgerFilesAre)
	sc.Step(`^the prose paths are "([^"]*)" and the prose steps are "([^"]*)"$`, w.proseIs)
	sc.Step(`^the CI steps are "([^"]*)" then a step that records it ran$`, func(step string) error {
		return w.ciStepsAre(step, "printf 'ran\\n' > "+recordingStepFile)
	})
	sc.Step(`^the header lint is the command "([^"]*)"$`, w.headerLintIs)
	sc.Step(`^the header lint is itos's built-in one$`, w.builtinHeaderLint)
	// The nightly's own steps, ci.nightly.steps, which ci run --nightly runs
	// in the order written (slice 133).
	sc.Step(`^the nightly steps are "([^"]*)" then a step that records it ran$`, func(step string) error {
		return w.nightlyStepsAre(step, "printf 'ran\\n' > "+recordingStepFile)
	})
	sc.Step(`^the nightly steps are "([^"]*)", then "([^"]*)"$`, func(first, second string) error {
		return w.nightlyStepsAre(first, second)
	})
	sc.Step(`^ci\.stop_at_first_failure is (true|false)$`, w.stopAtFirstFailureIs)
	sc.Step(`^work\.registry is "([^"]*)"$`, w.registryIs)
	sc.Step(`^the work registry at "([^"]*)" has the item "([^"]*)" with the status "([^"]*)"$`, w.registryAt)
	sc.Step(`^the work registry at "([^"]*)" with the item "([^"]*)" with the status "([^"]*)" is staged$`, w.stagedRegistryAt)
	sc.Step(`^the working tree's "([^"]*)" sets the item "([^"]*)" to the status "([^"]*)"$`, w.workingRegistry)
	sc.Step(`^the commit of a registry at "([^"]*)" with the item "([^"]*)" with the status "([^"]*)"$`, w.committedRegistryAt)
	sc.Step(`^an itos\.yaml with the unknown key "([^"]*)" is staged$`, w.stagedConfigKey)
	sc.Step(`^a ledger whose task "([^"]*)" has the unknown key "([^"]*)" is staged$`, w.stagedLedgerKey)
	sc.Step(`^the task "([^"]*)" has the static check "([^"]*)"$`, func(task, check string) error {
		return w.stagedChecks(task, staticCheck(check))
	})
	sc.Step(`^the task "([^"]*)" has a static check that records it ran$`, func(task string) error {
		return w.stagedChecks(task, staticCheck(recordingCheck))
	})
	sc.Step(`^the task "([^"]*)" has a check that records it ran, after push$`, func(task string) error {
		return w.stagedChecks(task, fmt.Sprintf("{ run: %q, after: push }", recordingCheck))
	})
	sc.Step(`^the task "([^"]*)" has the late check "([^"]*)"$`, func(task, check string) error {
		return w.stagedChecks(task, fmt.Sprintf("{ run: %q, cost: late }", check))
	})
	sc.Step(`^the task "([^"]*)" has the late check "([^"]*)" then a static check that records it ran$`, func(task, check string) error {
		return w.stagedChecks(task, fmt.Sprintf("{ run: %q, cost: late }", check), staticCheck(recordingCheck))
	})
	sc.Step(`^the tasks "([^"]*)" and "([^"]*)" each have the counting check$`, func(a, b string) error {
		if err := w.stagedChecks(a, countingCheck("run")); err != nil {
			return err
		}
		return w.stagedChecks(b, countingCheck("run"))
	})
	sc.Step(`^the task "([^"]*)" has the counting check as (run|fails)$`, func(task, mode string) error {
		return w.stagedChecks(task, countingCheck(mode))
	})
	sc.Step(`^the task "([^"]*)" has the fails: check "([^"]*)"$`, func(task, check string) error {
		return w.stagedChecks(task, fmt.Sprintf("{ fails: %q }", check))
	})
	sc.Step(`^the task "([^"]*)" has the fails: check "([^"]*)" with a timeout of (\d+) seconds?$`, func(task, check string, seconds int) error {
		return w.stagedChecks(task, fmt.Sprintf("{ fails: %q, timeout: %d }", check, seconds))
	})
	sc.Step(`^the task "([^"]*)" has the static fails: check "([^"]*)"$`, func(task, check string) error {
		return w.stagedChecks(task, fmt.Sprintf("{ fails: %q, cost: static }", check))
	})
	sc.Step(`^hooks\.commit_msg\.task_checks is (true|false)$`, w.taskChecksAre)
	sc.Step(`^hooks\.commit_msg\.check_timeout is (\d+)$`, w.checkTimeoutIs)
	sc.Step(`^work\.statuses is "([^"]*)"$`, w.statusesAre)
	sc.Step(`^the work registry has the item "([^"]*)" with the status "([^"]*)"$`, func(item, status string) error {
		return w.workingRegistry(startingRegistry, item, status)
	})
	sc.Step(`^the work registry has the item "([^"]*)" with the status "([^"]*)" and the item "([^"]*)" with the status "([^"]*)"$`, func(a, aStatus, b, bStatus string) error {
		return w.workingRegistryItems(startingRegistry, [][2]string{{a, aStatus}, {b, bStatus}})
	})
	sc.Step(`^work\.groups_key is "([^"]*)"$`, w.groupsKeyIs)
	sc.Step(`^the people file is missing$`, w.peopleFileMissing)
	sc.Step(`^no identity can be looked up$`, w.noIdentity)
	sc.Step(`^a gh on the PATH that never answers$`, w.ghNeverAnswers)
	sc.Step(`^a gh on the PATH signed in as "([^"]*)"$`, w.ghSignedInAs)
	sc.Step(`^the people file lists only "([^"]*)"$`, func(login string) error { return w.peopleAre(login) })
	sc.Step(`^the people file lists "([^"]*)" and "([^"]*)"$`, func(a, b string) error { return w.peopleAre(a, b) })
	sc.Step(`^itos proposes "([^"]*)" to start$`, w.proposesToStart)
	sc.Step(`^the work registry gives the group "([^"]*)" to the owner "([^"]*)" under "([^"]*)"$`, w.registryGroupOwner)
	sc.Step(`^the work registry has the item "([^"]*)" in the group "([^"]*)", which it does not list$`, w.registryUnlistedGroup)
	sc.Step(`^ledger\.group\.label is "([^"]*)"$`, func(label string) error {
		return w.configSets("ledger.group.label", label)
	})
	sc.Step(`^a feature file "([^"]*)" with the live scenario "([^"]*)"$`, w.featureFile)
	sc.Step(`^a feature file "([^"]*)" with the @wip scenario "([^"]*)"$`, w.wipFeatureFile)
	sc.Step(`^the committed feature file "([^"]*)" with the live scenario "([^"]*)"$`, w.committedFeatureFile)
	sc.Step(`^the kind's range check is the built-in moves rule, except for "([^"]*)"$`, w.movesRule)
	sc.Step(`^the moves rule allows renaming "([^"]*)" to "([^"]*)"$`, w.movesAllowRename)
	sc.Step(`^the moves rule's code is "([^"]*)"$`, w.movesCode)
	sc.Step(`^the committed feature file "([^"]*)" with the wip scenario "([^"]*)"$`, w.committedWipFeatureFile)
	sc.Step(`^the scenario "([^"]*)" is staged live$`, func(id string) error {
		return w.stageScenarioEdit(id, dropWip)
	})
	sc.Step(`^the scenario "([^"]*)" is staged wip$`, func(id string) error {
		return w.stageScenarioEdit(id, addWip)
	})
	sc.Step(`^the scenario "([^"]*)" is staged removed$`, func(id string) error {
		return w.stageScenarioEdit(id, removeScenario)
	})
	sc.Step(`^a new live scenario "([^"]*)" is staged in "([^"]*)"$`, w.stageNewLiveScenario)
	sc.Step(`^a change to the steps of the scenario "([^"]*)" is staged$`, func(id string) error {
		return w.stageScenarioEdit(id, changeSteps)
	})
	sc.Step(`^the scenario "([^"]*)" is staged renamed to "([^"]*)"$`, func(id, name string) error {
		return w.stageScenarioEdit(id, rename(name))
	})
	sc.Step(`^the scenario "([^"]*)" is staged moved to "([^"]*)"$`, w.stageScenarioMove)
	sc.Step(`^a change to the description of the feature in "([^"]*)" is staged$`, func(file string) error {
		return w.stageFeatureEdit(file, changeDescription)
	})
	sc.Step(`^a change to the name of the feature in "([^"]*)" is staged$`, func(file string) error {
		return w.stageFeatureEdit(file, renameFeature)
	})
	sc.Step(`^a change to the Background of the feature in "([^"]*)" is staged$`, func(file string) error {
		return w.stageFeatureEdit(file, changeBackground)
	})
	sc.Step(`^the commit "([^"]*)" naming the task "([^"]*)" and changing the steps of the scenario "([^"]*)" on top of it$`,
		w.commitEditing(changeSteps))
	sc.Step(`^the commit "([^"]*)" naming the task "([^"]*)" and turning the scenario "([^"]*)" wip on top of it$`,
		w.commitEditing(addWip))
	sc.Step(`^the smoke set lists only "([^"]*)"$`, w.smokeSetLists)
	sc.Step(`^a feature file "([^"]*)" with the live scenario "([^"]*)" is staged$`, w.featureFile)
	sc.Step(`^the committed smoke set lists only "([^"]*)"$`, w.committedSmokeSet)
	sc.Step(`^the smoke set listing "([^"]*)" and "([^"]*)" is staged$`, func(a, b string) error {
		return w.smokeSetListing(true, a, b)
	})
	sc.Step(`^the working tree's smoke set lists "([^"]*)" and "([^"]*)", unstaged$`, func(a, b string) error {
		return w.smokeSetListing(false, a, b)
	})
	sc.Step(`^smoke\.every_file is (true|false)$`, w.smokeEveryFileIs)
	sc.Step(`^the kind leaves out tag_prefix$`, w.noTagPrefix)
	sc.Step(`^a "([^"]*)" folder$`, w.folder)
	sc.Step(`^hooks\.bin is "([^"]*)"$`, w.hooksBinIs)
	sc.Step(`^ci\.cost\.static is "([^"]*)"$`, w.costStaticIs)
	sc.Step(`^ci\.cost\.keep_written_order is (true|false)$`, w.keepWrittenOrderIs)
	sc.Step(`^ci\.keep_step_order is (true|false)$`, func(value string) error {
		on := value == "true"
		w.config.keepStepOrder = &on
		return w.writeConfig()
	})
	sc.Step(`^ci\.covers says the step "([^"]*)" covers "([^"]*)"$`, w.coversIs)
	sc.Step(`^ci\.nightly_only is "([^"]*)"$`, w.nightlyOnlyIs)
	sc.Step(`^"([^"]*)" is a script that records it ran$`, w.recordingScript)
	sc.Step(`^"([^"]*)" is a script that records its arguments$`, w.argumentsScript)
	sc.Step(`^the kind "([^"]*)" runs a selection as "([^"]*)"$`, w.kindRunsSelection)
	sc.Step(`^the config sets "([^"]*)" to "([^"]*)"$`, w.configSets)
	sc.Step(`^the config sets "([^"]*)" to the YAML "([^"]*)"$`, w.configSetsYAML)
	sc.Step(`^the config's ledger groups are numeric$`, func() error { return w.configSetsYAML("ledger.group.numeric", "true") })
	sc.Step(`^the config has no ledger\.id$`, func() error {
		w.config.noLedgerID = true
		return w.writeConfig()
	})
	sc.Step(`^the ledger file "([^"]*)" holds the task "([^"]*)" with the check "([^"]*)"$`, w.ledgerFileHoldsTask)
	sc.Step(`^the staged file "([^"]*)" holding the lines:$`, func(path string, lines *godog.DocString) error {
		if err := w.write(path, lines.Content+"\n"); err != nil {
			return err
		}
		return w.git("add", "--", path)
	})
	sc.Step(`^the config's scenario kind has the range check "([^"]*)", builtin "([^"]*)", except_types "([^"]*)"$`,
		w.builtinRangeCheck)
	sc.Step(`^the config has the test kind "([^"]*)" with a command adapter and the wip_tag "([^"]*)"$`, w.commandKindWipTag)
	sc.Step(`^the tests kind "([^"]*)" has the id pattern "([^"]*)"$`, w.kindHasIDPattern)

	initializeReleaseSteps(sc, w)
	initializeExtensionSteps(sc, w)
	initializeStealthSteps(sc, w)
	initializeCommitSteps(sc, w)
	initializeOldGitSteps(sc, w)
	initializePushSteps(sc, w)
	initializeStatusFetchSteps(sc, w)
	initializePrePushRefSteps(sc, w)
	initializePushModeSteps(sc, w)
	initializePushThreadSteps(sc, w)
	initializeReadyWaitSteps(sc, w)
	initializeReadyRaceSteps(sc, w)
	initializeReadyFailedJobSteps(sc, w)
	initializeReviewSteps(sc, w)
	initializeReviewRequestSteps(sc, w)
	initializeReviewStatusSteps(sc, w)
	initializeOntoMainSteps(sc, w)
	initializePushMergeSteps(sc, w)
	initializeMergeSidesSteps(sc, w)
	initializeWorkDonePRSteps(sc, w)
	initializeCITrustSteps(sc, w)
	initializeCIJobsSteps(sc, w)
	initializeWatchSteps(sc, w)
	initializeWatchFailureSteps(sc, w)
	initializeShimSteps(sc, w)
	initializeGuardSteps(sc, w)
	initializeInitSteps(sc, w)
	initializeInitShimIdentitySteps(sc, w)
	initializeWorkSteps(sc, w)
	initializeShowSteps(sc, w)
	initializeNextSteps(sc, w)
	initializeBriefSteps(sc, w)
	initializeAttemptSteps(sc, w)
	initializeQueueRemovalSteps(sc, w)
	initializeQueueHistoryAssertion(sc, w)
	initializeFollowSteps(sc, w)
	initializeGuideSteps(sc, w)
	initializeUpgradeSteps(sc, w)
	initializeRangeSteps(sc, w)
	initializeMovesCommandSteps(sc, w)
	initializeDraftSteps(sc, w)
	initializeProofSteps(sc, w)
	initializeProofSummarySteps(sc, w)
	initializeProofReportSteps(sc, w)
	initializeCIHelpSteps(sc, w)
	initializeIDSteps(sc, w)
	initializePromoteSteps(sc, w)
	initializeTestsListSteps(sc, w)
	initializeTestsTSVSteps(sc, w)
	initializeSnapshotSteps(sc, w)
	initializeSnapshotContextSteps(sc, w)
	initializeEvidenceSteps(sc, w)
	initializeEvidenceDoneSteps(sc, w)

	sc.Step(`^itos verifies every commit up to HEAD$`, func() error { return w.itos("verify", "", "HEAD") })
	sc.Step(`^itos checks the config$`, func() error { return w.itos("config", "check") })
	sc.Step(`^itos checks the config as JSON$`, func() error { return w.itos("config", "check", "--json") })
	sc.Step(`^itos prints the defaults of the config$`, func() error { return w.itos("config", "check", "--print-defaults") })
	sc.Step(`^itos checks the work registry$`, func() error { return w.itos("work", "check") })
	sc.Step(`^itos verifies the commits after the first$`, func() error {
		if len(w.commits) == 0 {
			return errors.New("the repository has no commit yet")
		}
		return w.itos("verify", w.commits[0], "HEAD")
	})
	sc.Step(`^itos lists the "([^"]*)" footers of the commits after the first$`, func(key string) error {
		if len(w.commits) == 0 {
			return errors.New("the repository has no commit yet")
		}
		return w.itos("commit", "footers", key, w.commits[0], "HEAD")
	})
	sc.Step(`^itos checks the staged moves of the kind "([^"]*)"$`, func(kind string) error {
		return w.itos("tests", "moves", kind)
	})
	sc.Step(`^itos checks the smoke set$`, func() error { return w.itos("tests", "smoke", "check", "scenario") })
	sc.Step(`^itos installs the hooks$`, func() error { return w.itos("hook", "install") })
	sc.Step(`^itos runs the task "([^"]*)"$`, func(task string) error { return w.itos("task", task) })
	sc.Step(`^itos runs the task "([^"]*)" from "([^"]*)"$`, func(task, folder string) error {
		return w.itosIn(filepath.Join(w.dir, folder), "task", task)
	})
	sc.Step(`^itos runs the tasks "([^"]*)" and "([^"]*)"$`, func(a, b string) error { return w.itos("task", a, b) })
	sc.Step(`^itos runs the pending tasks$`, func() error { return w.itos("task", "--pending") })
	sc.Step(`^itos runs the tasks of the group "([^"]*)"$`, func(group string) error {
		return w.itos("task", "--group", group)
	})
	sc.Step(`^itos runs the tasks of the group "([^"]*)" by the flag "([^"]*)"$`, func(group, flag string) error {
		return w.itos("task", flag, group)
	})
	sc.Step(`^itos lists the tasks$`, func() error { return w.itos("task", "list") })
	// Every commit up to HEAD is the range an empty start gives (bug 33).
	sc.Step(`^itos runs CI (?:over every commit up to HEAD|with an empty range start)$`, func() error {
		return w.itos("ci", "run", "", "HEAD")
	})
	sc.Step(`^itos runs the nightly CI( with --json)?$`, func(withJSON string) error {
		if withJSON != "" {
			return w.itos("ci", "run", "--nightly", "--json")
		}
		return w.itos("ci", "run", "--nightly")
	})
	sc.Step(`^itos runs CI over the commits after the first$`, func() error {
		if len(w.commits) == 0 {
			return errors.New("the repository has no commit yet")
		}
		return w.itos("ci", "run", w.commits[0], "HEAD")
	})
	// What a platform job runs per push: the range's run of named tests alone
	// (slice 132).
	sc.Step(`^itos runs CI's named tests over the commits after the first$`, func() error {
		if len(w.commits) == 0 {
			return errors.New("the repository has no commit yet")
		}
		return w.itos("ci", "run", w.commits[0], "HEAD", "--tests")
	})
	sc.Step(`^itos plans CI over the commits after the first( with --json)?$`, func(withJSON string) error {
		if len(w.commits) == 0 {
			return errors.New("the repository has no commit yet")
		}
		args := []string{"ci", "plan", w.commits[0], "HEAD"}
		if withJSON != "" {
			args = append(args, "--json")
		}
		return w.itos(args...)
	})
	sc.Step(`^itos prints the help of "([^"]*)"$`, func(command string) error {
		return w.itos(append(strings.Fields(command), "--help")...)
	})
	// A quote inside the message is written \" and a backslash \\, as in
	// Revert \"chore: tidy the readme\" (bug 30).
	sc.Step(`^the commit-msg hook checks the message "((?:[^"\\]|\\.)*)"$`, func(message string) error {
		return w.commitMsgHook(unescapeQuoted(message))
	})
	sc.Step(`^the commit-msg hook checks the message:$`, func(message *godog.DocString) error {
		return w.commitMsgHook(message.Content + "\n")
	})
	// A docstring may not keep a leading blank line, as an editor leaves one
	// (bug 36).
	sc.Step(`^the commit-msg hook checks a message whose first line is blank, then "((?:[^"\\]|\\.)*)"$`, func(message string) error {
		return w.commitMsgHook("\n" + unescapeQuoted(message) + "\n")
	})

	sc.Step(`^itos exits with code (\d+)$`, w.exitsWith)
	sc.Step(`^its output says "([^"]*)"$`, w.outputSays)
	sc.Step(`^its output says `+goQuoted+`, its backslash escapes read as Go's$`, func(text string) error {
		text, err := goEscapes(text)
		if err != nil {
			return err
		}
		return w.outputSays(text)
	})
	sc.Step(`^its output says "([^"]*)", whatever its line breaks$`, w.outputSaysFolded)
	sc.Step(`^its output does not say "([^"]*)", whatever its line breaks$`, w.outputDoesNotSayFolded)
	// The range's start as a CI step is given it (slice 83).
	sc.Step(`^its output says "([^"]*)" with the first commit's full SHA$`, func(text string) error {
		if len(w.commits) == 0 {
			return errors.New("the repository has no commit yet")
		}
		return w.outputSays(text + w.commits[0])
	})
	sc.Step(`^its output does not say "([^"]*)"$`, w.outputDoesNotSay)
	sc.Step(`^its output names the rule "([^"]*)"$`, w.outputNamesRule)
	sc.Step(`^its output is a JSON report that is not valid$`, w.invalidJSONReport)
	sc.Step(`^its JSON lists the item "([^"]*)" with its title$`, w.jsonListsItem)
	sc.Step(`^its output lists "([^"]*)" as "([^"]*)"$`, w.outputLists)
	sc.Step(`^the counting check ran once$`, func() error { return w.countingCheckRan(1) })
	sc.Step(`^the range check started at the first commit$`, w.rangeCheckStartedAtFirst)
	sc.Step(`^the recording shell ran "([^"]*)"$`, w.recordingShellRan)
	sc.Step(`^the recording shell ran the range check$`, w.recordingShellRanRangeCheck)
	sc.Step(`^the recording step ran$`, func() error { return w.recordingStepRan(true) })
	sc.Step(`^the recording step did not run$`, func() error { return w.recordingStepRan(false) })
	sc.Step(`^the recording check ran$`, func() error { return w.recordingCheckRan(true) })
	sc.Step(`^the recording check did not run$`, func() error { return w.recordingCheckRan(false) })
	sc.Step(`^the file "([^"]*)" does not name "([^"]*)"$`, w.fileDoesNotName)
	sc.Step(`^"([^"]*)" was given "([^"]*)"$`, func(script, arg string) error {
		return w.scriptWasGiven(script, arg, true)
	})
	sc.Step(`^"([^"]*)" was not given "([^"]*)"$`, func(script, arg string) error {
		return w.scriptWasGiven(script, arg, false)
	})
}

func (w *world) setUp(s *godog.Scenario) error {
	root, err := moduleRoot()
	if err != nil {
		return err
	}
	w.root = root
	// Made before the scenario's first command, git's included.
	if w.coverDir, err = scenarioCoverDir(s); err != nil {
		return err
	}
	w.bin = os.Getenv("ITOS_BIN")
	switch {
	case w.bin != "":
	case coverBin != "":
		// The run measures coverage: the -cover build of this tree
		// (cover_test.go).
		w.bin = coverBin
	default:
		// The Go binary, built from this tree on demand: what the hooks and CI
		// run, and since the TypeScript left (T-062) the one implementation.
		w.bin = "tools/bin/itos"
	}
	if !filepath.IsAbs(w.bin) {
		w.bin = filepath.Join(root, w.bin)
	}
	if w.dir, err = os.MkdirTemp("", "itos-features-"); err != nil {
		return err
	}
	if w.support, err = os.MkdirTemp("", "itos-features-support-"); err != nil {
		return err
	}
	if err := w.initRepository(w.dir); err != nil {
		return err
	}
	return w.declareHooks(w.dir)
}

// The folder holding go.mod, above the working directory go test gives.
func moduleRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("no go.mod above the working directory")
		}
		dir = parent
	}
}

// The environment every command runs in: the caller's, less what would make
// git or itos read anything but the scratch repository (a hook's GIT_DIR, CI's
// settings), with no global or system git config and a fixed identity, and
// no background maintenance (noMaintenance), what keeps the launcher off the
// network and any real cache (launcherEnv),
// and the scenario's git link and extensions first on the PATH (pathFirst),
// the caller's PATH without its claude or its itos (callerPath) after them.
// With ITOS_CC_TEST_COVERDIR set, GOCOVERDIR is the scenario's coverage
// folder, whatever the caller's says (cover_test.go).
func (w *world) env() []string {
	var env []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(name, "GIT_") || strings.HasPrefix(name, "ITOS_") ||
			strings.HasPrefix(name, "GITHUB_") || strings.HasPrefix(name, "GH_") || name == "CI" ||
			name == "GOCOVERDIR" && w.coverDir != "" {
			continue
		}
		env = append(env, kv)
	}
	if w.coverDir != "" {
		env = append(env, "GOCOVERDIR="+w.coverDir)
	}
	env = append(env,
		"GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_CONFIG_NOSYSTEM=1",
	)
	env = append(env, noMaintenance...)
	env = append(env,
		"GIT_AUTHOR_NAME=itos features",
		"GIT_AUTHOR_EMAIL=features@localhost",
		"GIT_COMMITTER_NAME=itos features",
		"GIT_COMMITTER_EMAIL=features@localhost",
		"PATH="+w.basePath(),
	)
	env = append(env, w.launcherEnv()...)
	if first := w.pathFirst(); len(first) > 0 {
		env = append(env, "PATH="+strings.Join(append(first, w.basePath()), string(os.PathListSeparator)))
	}
	return env
}

// noMaintenance keeps git from maintaining a scenario's repository on its own. After a commit, a
// fetch or a merge, git starts git maintenance run --auto, detached, which takes and drops
// .git/objects/maintenance.lock (and, past gc.auto's threshold, gcs) after the command that
// started it has returned, so a step that snapshots the folder around a run ("writing nothing")
// could see a file neither itos nor the step wrote, as CI did under load on 2026-10-11 (T-143).
// maintenance.auto false starts none; gc.auto 0 leaves the gc it would run off too. Given as
// git's environment config, so every git a scenario runs reads it, itos's and the steps' alike.
var noMaintenance = []string{
	"GIT_CONFIG_COUNT=2",
	"GIT_CONFIG_KEY_0=maintenance.auto", "GIT_CONFIG_VALUE_0=false",
	"GIT_CONFIG_KEY_1=gc.auto", "GIT_CONFIG_VALUE_1=0",
}

// basePath is the PATH every command starts from: the caller's without its
// claude or its itos (callerPath), and without its gh too when the scenario
// has none.
func (w *world) basePath() string {
	if w.noGh {
		return pathHiding(slices.Concat(hiddenAlways, []string{"gh"})...)
	}
	return callerPath()
}

// The programs no scenario reaches on the caller's PATH: its claude, its itos
// and its itos extensions (itos-*). The itos the caller has installed may lag
// the tree, so a hook or a step that ran it would test that build instead of
// the one under test (T-087); and itos runs and lists every extension it
// finds, so one installed on the machine would change what a scenario sees, as
// T-080 found for the corpus. A scenario's own claude, extensions and itos
// (itosOnPath, the itos under test) go first on the PATH instead.
var hiddenAlways = []string{"claude", "itos", "itos-*"}

var (
	hiddenPathsMu sync.Mutex
	hiddenPaths   = map[string]string{}
	callerPathDir string
)

// callerPath is the caller's PATH with none of hiddenAlways on it, so no
// scenario reaches the Claude Code or the itos of the machine it runs on: each
// folder holding one is replaced by a folder of links to everything else in
// it, as the corpus's hide does, or left out where links cannot be made.
func callerPath() string { return pathHiding(hiddenAlways...) }

// pathHiding is the caller's PATH with none of the programs named on it, nor
// a git that is an itos, made once a run for each set of names, as callerPath
// hides hiddenAlways. A git shim of the caller's (itos git-shim install, slice
// 50) ran the global itos for a scenario's git commit and git push, its
// policy instead of the scratch repository's; it is told from the real git by
// the rule itos itself goes by (git.IsItos, bug 45), so every git a scenario's
// commands start is the real one, as the steps' own are (git.Bin, T-104).
func pathHiding(names ...string) string {
	hiddenPathsMu.Lock()
	defer hiddenPathsMu.Unlock()
	key := strings.Join(names, " ")
	if text, ok := hiddenPaths[key]; ok {
		return text
	}
	var folders []string
	for i, folder := range filepath.SplitList(os.Getenv("PATH")) {
		hidden := func(e os.DirEntry) bool {
			return isOneOf(e, names) || isOneOf(e, []string{"git"}) && git.IsItos(filepath.Join(folder, e.Name()))
		}
		entries, err := os.ReadDir(folder)
		if err != nil || !slices.ContainsFunc(entries, hidden) {
			folders = append(folders, folder)
			continue
		}
		if callerPathDir == "" {
			if callerPathDir, err = os.MkdirTemp("", "itos-features-path-"); err != nil {
				continue
			}
		}
		links := filepath.Join(callerPathDir, strconv.Itoa(len(hiddenPaths)), strconv.Itoa(i))
		if linkAllBut(folder, links, entries, hidden) == nil {
			folders = append(folders, links)
		}
	}
	text := strings.Join(folders, string(os.PathListSeparator))
	hiddenPaths[key] = text
	return text
}

// removeCallerPath removes the folders callerPath and pathHiding made.
func removeCallerPath() {
	hiddenPathsMu.Lock()
	defer hiddenPathsMu.Unlock()
	if callerPathDir != "" {
		_ = os.RemoveAll(callerPathDir)
	}
	callerPathDir, hiddenPaths = "", map[string]string{}
}

// isOneOf is whether a folder's entry is a program of the names the PATH
// would find: the name, or on windows the name with any extension. A name
// ending in * is a prefix, so itos-* is every itos extension.
func isOneOf(e os.DirEntry, names []string) bool {
	name := e.Name()
	same := func(a, b string) bool { return a == b }
	starts := strings.HasPrefix
	if runtime.GOOS == "windows" {
		name = strings.TrimSuffix(name, filepath.Ext(name))
		same = strings.EqualFold
		starts = func(s, prefix string) bool {
			return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
		}
	}
	return slices.ContainsFunc(names, func(n string) bool {
		if prefix, ok := strings.CutSuffix(n, "*"); ok {
			return starts(name, prefix)
		}
		return same(name, n)
	})
}

// linkAllBut makes links a folder of links to every entry of folder but the
// hidden ones.
func linkAllBut(folder, links string, entries []os.DirEntry, hidden func(os.DirEntry) bool) error {
	if err := os.MkdirAll(links, 0o755); err != nil {
		return err
	}
	for _, e := range entries {
		if hidden(e) {
			continue
		}
		if err := os.Symlink(filepath.Join(folder, e.Name()), filepath.Join(links, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

func (w *world) git(args ...string) error { return w.gitIn(w.dir, args...) }

// git run in the folder dir.
func (w *world) gitIn(dir string, args ...string) error {
	cmd := exec.Command(git.Bin(runtime.GOOS), args...)
	cmd.Dir = dir
	cmd.Env = w.env()
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return nil
}

func (w *world) head() (string, error) {
	if sha, ok := headSHA(w.dir); ok {
		return sha, nil
	}
	cmd := exec.Command(git.Bin(runtime.GOOS), "rev-parse", "HEAD")
	cmd.Dir = w.dir
	cmd.Env = w.env()
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

func (w *world) write(path, text string) error {
	full := filepath.Join(w.dir, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	return os.WriteFile(full, []byte(text), 0o644)
}

// The same, executable (writeExecutable).
func (w *world) writeScript(path, text string) error {
	full := filepath.Join(w.dir, path)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	return writeExecutable(full, []byte(text))
}

// Every file staged, then one commit with the message.
func (w *world) commit(message string) error {
	if err := w.git("add", "-A"); err != nil {
		return err
	}
	if err := w.git("commit", "-q", "--no-verify", "-m", message); err != nil {
		return err
	}
	sha, err := w.head()
	if err != nil {
		return err
	}
	w.commits = append(w.commits, sha)
	return nil
}

// A word for sh: the text in single quotes.
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// The scratch repository's itos.yaml: a ledger of tasks/phase-<n>.yaml (or
// where the scenario moved it), the Conventional Commit types, a ledger footer
// the non-feature types need (Task:, unless the scenario calls it otherwise),
// a scenario footer when there is a kind of named tests, docs commits held to
// prose (feature files included, as this repository's are), a CI, and a
// people list, plus what the scenario set.
func (w *world) writeConfig() error {
	var b strings.Builder
	if w.config.schemaLine != "" {
		b.WriteString(w.config.schemaLine + "\n")
	}
	b.WriteString("version: 1\n")
	if p := w.config.pin; p != nil {
		fmt.Fprintf(&b, "pin: { version: %q, checksums: %q }\n", p[0], p[1])
	}
	for _, c := range w.config.comments {
		b.WriteString(c + "\n")
	}
	if w.config.recordingShell {
		fmt.Fprintf(&b, "shell: [%q]\n", w.recordingShellPath())
	}
	// A key the scenario sets that this section already writes replaces its
	// value here, where a second key would make the config unreadable.
	files := fmt.Sprintf("%q", w.ledgerFilesPattern())
	if set, ok := w.setting("ledger.files"); ok {
		files = set.written()
	}
	fmt.Fprintf(&b, "ledger:\n  files: %s\n", files)
	if set, ok := w.setting("ledger.id"); ok {
		fmt.Fprintf(&b, "  id: %s\n", set.written())
	} else if !w.config.noLedgerID {
		b.WriteString("  id: \"T-\\\\d+\"\n")
	}
	b.WriteString(w.settingsUnder("ledger"))
	footer := w.config.ledgerFooter
	if footer == "" {
		footer = "Task"
	}
	fmt.Fprintf(&b, `commits:
  types: [feat, fix, refactor, perf, test, build, ci, chore, docs, style, revert]
  footers:
    %s:
      source: ledger
`, footer)
	b.WriteString(`      required_for: [refactor, perf, test, build, ci, chore, revert]
      validate_for: all
      read_at: commit
`)
	if kind := w.testsKind(); kind != "" {
		fmt.Fprintf(&b, `    Scenarios:
      source: { tests: %s }
      strip_prefix: "@"
      validate_for: [feat, fix]
      must_be_live: true
`, kind)
	}
	if w.config.itemFooter {
		fmt.Fprintf(&b, `    Item:
      source: registry
      validate_for: all
      read_at: commit
      in_place_of: { %s: [test, docs, chore] }
`, footer)
	}
	if t := w.config.textFooter; t != nil {
		fmt.Fprintf(&b, "    %s:\n      source: text\n      required_for: [%s]\n", t.key, strings.Join(t.types, ", "))
		if t.since != "" {
			fmt.Fprintf(&b, "      since: %q\n", t.since)
		}
	}
	b.WriteString(`  scopes:
    docs: { only: ["**/*.md", "docs/**", "tasks/**", "features/**/*.feature"] }
`)
	if w.config.featMustTouch != "" {
		fmt.Fprintf(&b, "    feat: { must_touch: [%q] }\n", w.config.featMustTouch)
	}
	if c := w.config.choreNeverExcept; c != nil {
		fmt.Fprintf(&b, "    chore: { never: [%q], except: [%q] }\n", c[0], c[1])
	}
	if w.config.since != "" {
		fmt.Fprintf(&b, "  since: %q\n", w.config.since)
	}
	if w.config.headerLintCommand != "" {
		lint := w.config.headerLintCommand
		fmt.Fprintf(&b, "  header_lint:\n    hook: %q\n    stdin: %q\n", lint, lint)
	} else if w.config.headerLintBuiltin {
		b.WriteString("  header_lint:\n    use: builtin\n")
	}
	b.WriteString(w.settingsUnder("commits"))
	if kind := w.testsKind(); kind != "" {
		root := w.config.scenarioRoot
		if root == "" {
			root = "features"
		}
		fmt.Fprintf(&b, `tests:
  %s:
    root: %q
    id: %s
`, kind, root, w.kindID(kind, `"ID-[A-Z]+-\\d+"`))
		if !w.config.noTagPrefix {
			b.WriteString("    tag_prefix: \"@\"\n")
		}
		if w.config.scenarioWipTag != "" {
			fmt.Fprintf(&b, "    wip_tag: %q\n", w.config.scenarioWipTag)
		}
		if a := w.config.adapter; a != nil {
			fmt.Fprintf(&b, "    adapter: { command: %q, supports_at: %t }\n", w.adapterCommand(), a.supportsAt)
		}
	}
	if w.config.runSelect != "" && w.config.ciTests == "" {
		fmt.Fprintf(&b, "    run:\n      select: %q\n      ids_pattern: \"@(?:{ids})\\\\b\"\n", w.config.runSelect)
	}
	if w.config.ciTests != "" {
		// A runner that only says what it would run, as the conformance case's
		// does, and a check written as "run-scenarios <pattern>" read back as a
		// selection of the kind.
		selection := w.config.runSelect
		if selection == "" {
			selection = "printf 'run %s\\n' {pattern}"
		}
		fmt.Fprintf(&b, "    run:\n      whole: \"echo run every scenario\"\n      select: %q\n", selection)
		b.WriteString(`      ids_pattern: "@(?:{ids})\\b"
    recognize:
      - { command: "run-scenarios {pattern}", as: pattern }
`)
		for _, command := range w.config.smokeRuns {
			fmt.Fprintf(&b, "      - { command: %q, as: smoke }\n", command)
		}
	}
	if w.config.smokeConfig != "" {
		fmt.Fprintf(&b, "    smoke: %s\n", w.config.smokeConfig)
	} else if w.config.smoke || w.config.ciTests != "" {
		b.WriteString("    smoke:\n      file: features/smoke.yaml\n")
		if w.config.smokeEveryFile != nil {
			fmt.Fprintf(&b, "      every_file: %t\n", *w.config.smokeEveryFile)
		}
	}
	if w.config.rangeCheck || w.config.moves != nil {
		b.WriteString("    range_checks:\n")
	}
	if w.config.rangeCheck {
		record := "printf '%s\\n' {from} > " + quote(filepath.Join(w.support, "range-from"))
		fmt.Fprintf(&b, "      - name: record\n        range: %q\n", record)
	}
	if m := w.config.moves; m != nil {
		name := m.name
		if name == "" {
			name = "moves"
		}
		fmt.Fprintf(&b, "      - name: %s\n        builtin: moves\n        except_types: [%s]\n",
			name, strings.Join(m.exceptTypes, ", "))
		if m.ignoredTags != nil {
			fmt.Fprintf(&b, "        ignored_tags: [%s]\n", strings.Join(yamlQuoted(m.ignoredTags), ", "))
		}
		if len(m.code) > 0 {
			fmt.Fprintf(&b, "        code: [%s]\n", strings.Join(yamlQuoted(m.code), ", "))
		}
		if len(m.renames) > 0 {
			b.WriteString("        allowed_renames:\n")
			for _, r := range m.renames {
				fmt.Fprintf(&b, "          %q: %q\n", r[0], r[1])
			}
		}
	}
	if k := w.config.commandKind; k != nil {
		if w.testsKind() == "" {
			b.WriteString("tests:\n")
		}
		command := k.command
		if command == "" {
			command = "true"
		}
		at := ""
		if k.supportsAt != nil {
			at = fmt.Sprintf(", supports_at: %t", *k.supportsAt)
		}
		fmt.Fprintf(&b, "  %s:\n    adapter: { command: %q%s }\n    wip_tag: %q\n", k.name, command, at, k.wipTag)
		if id, ok := w.config.kindIDs[k.name]; ok {
			fmt.Fprintf(&b, "    id: %q\n", id)
		}
	}
	b.WriteString(w.ciSection())
	if !w.config.noWork {
		w.writeWork(&b)
	}
	if w.config.hooksBin != "" || w.config.taskChecks != nil || w.config.checkTimeout > 0 ||
		w.config.prePushRecord || w.config.prePushBases || w.config.prePushCommit != "" {
		b.WriteString("hooks:\n")
	}
	if w.config.hooksBin != "" {
		fmt.Fprintf(&b, "  bin: %q\n", w.config.hooksBin)
	}
	if w.config.prePushRecord {
		record := "printf '%s\\n' ran >> " + quote(w.prePushRecord())
		fmt.Fprintf(&b, "  pre_push: { per_base: %q, whole: %q }\n", record, record)
	}
	if w.config.prePushBases {
		record := quote(w.prePushRecord())
		fmt.Fprintf(&b, "  pre_push: { per_base: %q, whole: %q }\n",
			`printf '%s\n' "per_base {base}" >> `+record, `printf '%s\n' whole >> `+record)
	}
	if c := w.config.prePushCommit; c != "" {
		fmt.Fprintf(&b, "  pre_push: { per_base: %q, whole: %q }\n", c, c)
	}
	if w.config.taskChecks != nil || w.config.checkTimeout > 0 {
		b.WriteString("  commit_msg:\n")
		if w.config.taskChecks != nil {
			fmt.Fprintf(&b, "    task_checks: %t\n", *w.config.taskChecks)
		}
		if w.config.checkTimeout > 0 {
			fmt.Fprintf(&b, "    check_timeout: %d\n", w.config.checkTimeout)
		}
	}
	b.WriteString(w.proofSection())
	for _, s := range w.config.settings {
		path := strings.Split(s.key, ".")
		if path[0] == "ledger" || path[0] == "commits" || path[0] == "ci" || path[0] == "work" && len(path) >= 2 && !w.config.noWork {
			continue
		}
		if s.flow {
			b.WriteString(flowSetting(path, s.written()) + "\n")
			continue
		}
		b.WriteString(nested(path, s.written(), 0))
	}
	for _, text := range w.config.extraYAML {
		b.WriteString(text)
	}
	return w.write(w.configFile(), b.String())
}

// writeWork writes the config's work section: the registry, groups key,
// statuses and tags the scenario set, a key of work the scenario sets (work.decisions),
// and the people file unless it names none. The section is one flow mapping,
// so a setting under work goes in it rather than in a second work key.
func (w *world) writeWork(b *strings.Builder) {
	b.WriteString("work: { ")
	if w.config.registry != "" {
		fmt.Fprintf(b, "registry: %q, ", w.config.registry)
	}
	for _, s := range w.config.settings {
		if path := strings.Split(s.key, "."); path[0] == "work" && len(path) >= 2 {
			fmt.Fprintf(b, "%s, ", flowSetting(path[1:], s.written()))
		}
	}
	if w.config.groupsKey != "" {
		fmt.Fprintf(b, "groups_key: %q, ", w.config.groupsKey)
	}
	if w.config.statuses != nil {
		fmt.Fprintf(b, "statuses: [%s], ", strings.Join(w.config.statuses, ", "))
	}
	if w.config.workTags != nil {
		fmt.Fprintf(b, "tags: [%s], ", strings.Join(w.config.workTags, ", "))
	}
	if !w.config.noPeople {
		b.WriteString("people: { source: yaml, file: people.yaml } ")
	}
	b.WriteString("}\n")
}

// The scratch config's one kind of named tests, when the scenario needs one:
// scenario, or the kind its CI steps run. Its footer, Scenarios:, is required
// for no type, so a scenario that names none is judged as before it.
func (w *world) testsKind() string {
	switch {
	case w.config.ciTests != "":
		return w.config.ciTests
	case w.config.rangeCheck || w.config.smoke || w.config.moves != nil || w.config.scenarios || w.config.adapter != nil:
		return "scenario"
	}
	return ""
}

// A path of itos's config and data as the scratch repository holds it: in
// the root, or in the folder of the git folder that the stealth mode reads.
func (w *world) data(path string) string { return filepath.Join(w.dataDir, path) }

// The scratch config's ci section: the CI steps the scenario gives, none when
// it gives none, since a scenario that runs CI for a task's checks or a
// footer's names needs no step of its own, and the CI settings it sets.
func (w *world) ciSection() string {
	if w.config.ciWatchOnly != "" {
		return fmt.Sprintf("ci:\n  watch:\n    provider: github\n    github: { workflow: %q }\n", w.config.ciWatchOnly) +
			w.settingsUnder("ci")
	}
	var b strings.Builder
	b.WriteString("ci:\n  steps:")
	if len(w.config.ciSteps) == 0 && len(w.config.ciStepsYAML) == 0 && w.config.ciTests == "" {
		b.WriteString(" []")
	}
	b.WriteString("\n")
	for _, line := range w.config.ciStepsYAML {
		b.WriteString("    " + line + "\n")
	}
	for _, step := range w.config.ciSteps {
		fmt.Fprintf(&b, "    - %q\n", step)
	}
	if w.config.ciTests != "" {
		fmt.Fprintf(&b, "    - { tests: %s }\n", w.config.ciTests)
	}
	if len(w.config.nightlySteps) > 0 {
		b.WriteString("  nightly:\n    steps:\n")
		for _, step := range w.config.nightlySteps {
			fmt.Fprintf(&b, "      - %q\n", step)
		}
	}
	if w.config.stopAtFirst != nil {
		fmt.Fprintf(&b, "  stop_at_first_failure: %t\n", *w.config.stopAtFirst)
	}
	if w.config.keepStepOrder != nil {
		fmt.Fprintf(&b, "  keep_step_order: %t\n", *w.config.keepStepOrder)
	}
	if len(w.config.costStatic) > 0 || w.config.keepWrittenOrder != nil {
		b.WriteString("  cost:\n")
	}
	if len(w.config.costStatic) > 0 {
		b.WriteString("    static:\n")
		for _, pattern := range w.config.costStatic {
			fmt.Fprintf(&b, "      - %q\n", pattern)
		}
	}
	if w.config.keepWrittenOrder != nil {
		fmt.Fprintf(&b, "    keep_written_order: %t\n", *w.config.keepWrittenOrder)
	}
	if len(w.config.covers) > 0 {
		b.WriteString("  covers:\n")
		for _, rule := range w.config.covers {
			fmt.Fprintf(&b, "    - { by: %q, matches: %q }\n", rule.by, rule.matches)
		}
	}
	if len(w.config.nightlyOnly) > 0 {
		b.WriteString("  nightly_only:\n")
		for _, command := range w.config.nightlyOnly {
			fmt.Fprintf(&b, "    - %q\n", command)
		}
	}
	if w.config.proseSteps != "" {
		fmt.Fprintf(&b, "  prose: { paths: [%q], steps: [%q] }\n", w.config.prosePaths, w.config.proseSteps)
	}
	if r := w.config.rangeGitHub; r != "" {
		fmt.Fprintf(&b, "  range:\n    provider: github\n    github: { workflow: %q }\n", r)
	}
	b.WriteString(w.watchSection())
	b.WriteString(w.settingsUnder("ci"))
	return b.String()
}

// A key path set to a value, as written, in a flow mapping: key: "value",
// or key: { … } for a longer path.
func flowSetting(path []string, value string) string {
	if len(path) == 1 {
		return path[0] + ": " + value
	}
	return path[0] + ": { " + flowSetting(path[1:], value) + " }"
}

// The scenario's settings under a section the config writes, as lines below it.
// The scenario's setting of a key path, the last when it sets it twice.
func (w *world) setting(key string) (setting, bool) {
	for i := len(w.config.settings) - 1; i >= 0; i-- {
		if w.config.settings[i].key == key {
			return w.config.settings[i], true
		}
	}
	return setting{}, false
}

// replacedLedgerKeys are the ledger keys writeConfig writes itself, a
// setting of which replaces the value it writes.
var replacedLedgerKeys = []string{"ledger.files", "ledger.id"}

func (w *world) settingsUnder(section string) string {
	var b strings.Builder
	for _, s := range w.config.settings {
		if slices.Contains(replacedLedgerKeys, s.key) {
			continue
		}
		if path := strings.Split(s.key, "."); path[0] == section && len(path) > 1 {
			if s.flow {
				b.WriteString("  " + flowSetting(path[1:], s.written()) + "\n")
				continue
			}
			b.WriteString(nested(path[1:], s.written(), 1))
		}
	}
	return b.String()
}

// The YAML lines that set the key path to a value, as written, the first key
// at the given depth.
func nested(path []string, value string, depth int) string {
	var b strings.Builder
	for i, key := range path {
		b.WriteString(strings.Repeat("  ", depth+i) + key + ":")
		if i < len(path)-1 {
			b.WriteString("\n")
		}
	}
	b.WriteString(" " + value + "\n")
	return b.String()
}

// Where a scratch repository's work registry starts: itos's default.
const startingRegistry = "tasks/work-items.yaml"

// The files every scratch repository starts with: its config, a ledger with
// the tasks, none with a check, an empty work registry and its people, where
// the scenario keeps itos's data, and a README.
func (w *world) startingFiles(tasks ...string) error {
	w.ledger = nil
	for _, id := range tasks {
		w.ledger = append(w.ledger, ledgerTask{id: id})
	}
	files := map[string]string{
		w.data(w.ledgerPath()):   w.ledgerText(),
		w.data(startingRegistry): "phases: {}\nitems: []\n",
		w.data("people.yaml"):    "- someone\n",
		"README.md":              "# Scratch\n",
	}
	for path, text := range files {
		if err := w.write(path, text); err != nil {
			return err
		}
	}
	return w.writeConfig()
}

// Each task's title, by its place in the ledger, so that no title is a word a
// status line could be read as.
var taskTitles = []string{"Tidy", "Sweep", "Dust"}

// The scratch ledger's files, as ledger.files gives them.
func (w *world) ledgerFilesPattern() string {
	if w.config.ledgerFiles == "" {
		return "tasks/phase-{group}.yaml"
	}
	return w.config.ledgerFiles
}

// The scratch ledger's one file, of phase 1.
func (w *world) ledgerPath() string {
	return strings.ReplaceAll(w.ledgerFilesPattern(), "{group}", "1")
}

// The scratch ledger, the one file ledgerPath names: one line a task, with its
// checks.
func (w *world) ledgerText() string {
	var b strings.Builder
	for i, task := range w.ledger {
		fmt.Fprintf(&b, "- { id: %s, type: chore, title: %s", task.id, taskTitles[i%len(taskTitles)])
		if len(task.checks) > 0 {
			fmt.Fprintf(&b, ", done_when: [%s]", strings.Join(task.checks, ", "))
		}
		if task.why != "" {
			fmt.Fprintf(&b, ", why: %q", task.why)
		}
		b.WriteString(" }\n")
	}
	return b.String()
}

// Given steps.

// A template's squashed first commit, judged by a header lint it fails: the
// built-in one, config-conventional's rules.
func (w *world) templateRepository(message string) error {
	w.config.headerLintBuiltin = true
	if err := w.startingFiles("T-001"); err != nil {
		return err
	}
	return w.commit(message)
}

// One commit of the one path, changed, whatever else the working tree holds:
// a range that touches only it.
func (w *world) commitTouchingOnly(message, path string) error {
	full := filepath.Join(w.dir, path)
	text, err := os.ReadFile(full)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := w.write(path, string(text)+"A line for "+message+".\n"); err != nil {
		return err
	}
	if err := w.git("add", "--", path); err != nil {
		return err
	}
	if err := w.git("commit", "-q", "--no-verify", "-m", message, "--", path); err != nil {
		return err
	}
	sha, err := w.head()
	if err != nil {
		return err
	}
	w.commits = append(w.commits, sha)
	return nil
}

// The text a scenario's file is committed with: enough lines that git's
// rename detection pairs it with itself moved.
func fileText(path string) string {
	return "The file " + path + ".\nIts second line.\nIts third line.\n"
}

// The path, new, committed alone on top of HEAD, whatever else is staged.
func (w *world) fileCommitted(path string) error {
	if err := w.write(path, fileText(path)); err != nil {
		return err
	}
	if err := w.git("add", "--", path); err != nil {
		return err
	}
	if err := w.git("commit", "-q", "--no-verify", "-m", "chore: add "+path, "--", path); err != nil {
		return err
	}
	sha, err := w.head()
	if err != nil {
		return err
	}
	w.commits = append(w.commits, sha)
	return nil
}

// The path, new, added to the first commit itself, which must still be HEAD:
// the commits after the first are then only those the scenario makes next.
func (w *world) fileInFirstCommit(path string) error {
	if len(w.commits) != 1 {
		return fmt.Errorf("the repository has %d commits, not just the first", len(w.commits))
	}
	if err := w.write(path, fileText(path)); err != nil {
		return err
	}
	if err := w.git("add", "--", path); err != nil {
		return err
	}
	if err := w.git("commit", "-q", "--no-verify", "--amend", "--no-edit", "--", path); err != nil {
		return err
	}
	sha, err := w.head()
	if err != nil {
		return err
	}
	w.commits[0] = sha
	return nil
}

// git mv of the path to its new name, staged: git's rename detection pairs
// the two, its content being unchanged.
func (w *world) stageRename(from, to string) error {
	if err := os.MkdirAll(filepath.Dir(filepath.Join(w.dir, to)), 0o755); err != nil {
		return err
	}
	return w.git("mv", "--", from, to)
}

// The path made a symlink in the index alone (a type change, git's T), so
// that no filesystem link is needed where there are none, as on Windows.
func (w *world) stageSymlink(path string) error {
	file := filepath.Join(w.support, "symlink-target")
	if err := os.WriteFile(file, []byte("elsewhere.js"), 0o644); err != nil {
		return err
	}
	blob, err := w.gitOutput("hash-object", "-w", "--no-filters", file)
	if err != nil {
		return err
	}
	return w.git("update-index", "--cacheinfo", "120000,"+strings.TrimSpace(blob)+","+path)
}

// One commit on top of HEAD that renames the path, unchanged, and touches
// nothing else.
func (w *world) commitRenaming(message, from, to string) error {
	if err := w.stageRename(from, to); err != nil {
		return err
	}
	if err := w.git("commit", "-q", "--no-verify", "-m", message, "--", from, to); err != nil {
		return err
	}
	sha, err := w.head()
	if err != nil {
		return err
	}
	w.commits = append(w.commits, sha)
	return nil
}

// A merge commit on top of HEAD, with the message: a topic line and the main
// line each move on by one chore commit naming the ledger's first task, each
// adding a file of its own (topic.md, main.md), so that both pass the rules
// themselves and the merge brings both; the merge's tree is the two combined,
// as git's merge would make it, and with a change of its own (own not "") the
// path given changed in it alone, in no parent. Built with git's plumbing in
// a scratch index, so that what the scenario staged stays staged and out of
// every commit, and HEAD's branch moved to the merge.
func (w *world) mergeCommit(message, own string) error {
	if len(w.ledger) == 0 {
		return errors.New("the repository's ledger has no task to name")
	}
	base, err := w.head()
	if err != nil {
		return err
	}
	s := w.scratchIndex()
	task := w.ledger[0].id
	topicText := map[string]string{"topic.md": "The topic.\n"}
	topic, err := s.commitOn(base, "chore: add the topic\n\nTask: "+task+"\n", topicText)
	if err != nil {
		return err
	}
	mainLine, err := s.commitOn(base, "chore: add the main line\n\nTask: "+task+"\n", map[string]string{"main.md": "The main line.\n"})
	if err != nil {
		return err
	}
	merged := topicText
	if own != "" {
		merged[own] = "A change of the merge's own.\n"
	}
	mergeTree, err := s.tree(mainLine, merged)
	if err != nil {
		return err
	}
	merge, err := s.commit(mergeTree, message+"\n", mainLine, topic)
	if err != nil {
		return err
	}
	if _, err := s.git("update-ref", "HEAD", merge); err != nil {
		return err
	}
	w.commits = append(w.commits, topic, mainLine, merge)
	return nil
}

// The config's ledger footer, the one whose source is the ledger, under this
// key instead of Task.
func (w *world) ledgerFooterIs(key string) error {
	w.config.ledgerFooter = key
	return w.writeConfig()
}

// The scratch ledger moved to the file of phase 1 the pattern names, its tasks
// as they were, and ledger.files following it. The old file is removed, so
// nothing is left where itos read the ledger before; the registry stays where
// it is.
func (w *world) ledgerFilesAre(pattern string) error {
	if err := os.Remove(filepath.Join(w.dir, w.ledgerPath())); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	w.config.ledgerFiles = pattern
	if err := w.write(w.ledgerPath(), w.ledgerText()); err != nil {
		return err
	}
	return w.writeConfig()
}

// A footer of free text under the key, required for the types the
// comma-separated list names.
func (w *world) requiresTextFooter(key, types string) error {
	t := &textFooter{key: key}
	for _, typ := range strings.Split(types, ",") {
		t.types = append(t.types, strings.TrimSpace(typ))
	}
	w.config.textFooter = t
	return w.writeConfig()
}

// The footer of free text required only of the commits after HEAD: its since
// is HEAD's full SHA.
func (w *world) textFooterSinceHead(key string) error {
	t := w.config.textFooter
	if t == nil || t.key != key {
		return fmt.Errorf("the config has no %q footer of free text", key)
	}
	head, err := w.head()
	if err != nil {
		return err
	}
	t.since = head
	return w.writeConfig()
}

func (w *world) proseIs(paths, steps string) error {
	w.config.prosePaths, w.config.proseSteps = paths, steps
	return w.writeConfig()
}

func (w *world) commitOnTop(message string) error {
	if err := w.write("README.md", "# Scratch\n\nA line for "+message+".\n"); err != nil {
		return err
	}
	return w.commit(message)
}

func (w *world) repositoryWithTask(tasks ...string) error {
	if err := w.startingFiles(tasks...); err != nil {
		return err
	}
	return w.commit("chore: start\n\nTask: " + strings.Join(tasks, " ") + "\n")
}

func (w *world) stageChange(path string) error {
	full := filepath.Join(w.dir, path)
	text, err := os.ReadFile(full)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := w.write(path, string(text)+"A staged change.\n"); err != nil {
		return err
	}
	return w.git("add", "--", path)
}

// The ledger's folder, tasks/, gone from the working tree, the index and HEAD:
// a repository whose config has a ledger footer and no ledger. Its removal is
// committed alone, whatever else is staged, so that the commit-msg hook checks
// a commit that stages none of itos's data, and reads no ledger in the index
// or, falling back, in the working tree.
func (w *world) ledgerFolderMissing() error {
	if err := os.RemoveAll(filepath.Join(w.dir, "tasks")); err != nil {
		return err
	}
	if err := w.git("rm", "-r", "-q", "--cached", "--", "tasks"); err != nil {
		return err
	}
	if err := w.git("commit", "-q", "--no-verify", "-m", "chore: drop the ledger", "--", "tasks"); err != nil {
		return err
	}
	sha, err := w.head()
	if err != nil {
		return err
	}
	w.commits = append(w.commits, sha)
	return nil
}

// commitlint's conventional config is the rules the built-in lint holds,
// under commitlint's rule ids and words, so the scenarios that name it run
// the built-in one: commitlint left this repository when it switched to it
// (T-063), and the scenarios' text stays as it was (PLAN.md's risks).
func (w *world) conventionalHeaderLint() error {
	return w.builtinHeaderLint()
}

func (w *world) sinceFirstCommit() error {
	if len(w.commits) == 0 {
		return errors.New("the repository has no commit yet")
	}
	return w.sinceIs(w.commits[0])
}

func (w *world) sinceIs(value string) error {
	w.config.since = value
	return w.writeConfig()
}

// A clone of the scratch repository one commit deep, as actions/checkout
// makes by default, with the files the repository has not committed (its
// config among them) laid into it: only its history is shorter. itos and every
// later step run in the clone, itos's hooks declared in its git config
// (declareHooks). A plain path clone ignores --depth, so the clone is of a
// file:// URL.
func (w *world) shallowClone() error {
	clone, err := os.MkdirTemp("", "itos-features-clone-")
	if err != nil {
		return err
	}
	if err := w.git("clone", "-q", "--depth", "1", "file://"+w.dir, clone); err != nil {
		os.RemoveAll(clone)
		return err
	}
	if err := w.declareHooks(clone); err != nil {
		os.RemoveAll(clone)
		return err
	}
	if err := w.layUncommitted(clone); err != nil {
		os.RemoveAll(clone)
		return err
	}
	w.origin, w.dir = w.dir, clone
	return nil
}

// The files the scratch repository has not committed, laid into a clone of
// it.
func (w *world) layUncommitted(clone string) error {
	cmd := exec.Command(git.Bin(runtime.GOOS), "ls-files", "-z", "--modified", "--others", "--exclude-standard")
	cmd.Dir = w.dir
	cmd.Env = w.env()
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("git ls-files: %w", err)
	}
	for _, path := range strings.Split(strings.TrimRight(string(out), "\x00"), "\x00") {
		if path == "" {
			continue
		}
		if err := layFile(filepath.Join(w.dir, path), filepath.Join(clone, path)); err != nil {
			return err
		}
	}
	return nil
}

// The file at from, its mode kept, written at to; to removed when from is.
func layFile(from, to string) error {
	info, err := os.Stat(from)
	if errors.Is(err, os.ErrNotExist) {
		return os.RemoveAll(to)
	}
	if err != nil {
		return err
	}
	text, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	return os.WriteFile(to, text, info.Mode().Perm())
}

func (w *world) recordingRangeCheck() error {
	w.config.rangeCheck = true
	return w.writeConfig()
}

// The recording shell: a script in the support folder that appends each
// command it is given to shell-log beside it, then runs it with sh -c (on
// windows script-exe running it, program_test.go).
func (w *world) recordingShellPath() string {
	return programPath(filepath.Join(w.support, "recording-shell"))
}

func (w *world) recordingShell() error {
	script := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' \"$1\" >> %s\nexec sh -c \"$1\"\n",
		quote(filepath.Join(w.support, "shell-log")))
	if err := w.writeProgram(filepath.Join(w.support, "recording-shell"), script); err != nil {
		return err
	}
	w.config.recordingShell = true
	return w.writeConfig()
}

// The ledger's task, with one check and no cost: of its own, staged: the
// commit-msg hook reads the ledger as the commit will hold it, and itos task
// reads the working tree, which holds the same.
func (w *world) taskHasCheck(task, check string) error {
	return w.stagedChecks(task, fmt.Sprintf("{ run: %q }", check))
}

// The ledger's task, with one check and no cost: of its own, committed with
// the ledger alone, what else is staged left staged: a clone made after has
// it, so work done finds nothing unpushed (slice 101). The stealth mode's
// ledger, in the git folder, is only written.
func (w *world) taskHasCommittedCheck(task, check string) error {
	if err := w.stagedChecks(task, fmt.Sprintf("{ run: %q }", check)); err != nil || w.dataDir != "" {
		return err
	}
	if err := w.git("commit", "-q", "--no-verify", "-m", "docs: a check", "--", w.ledgerPath()); err != nil {
		return err
	}
	sha, err := w.head()
	if err != nil {
		return err
	}
	w.commits = append(w.commits, sha)
	return nil
}

// The ledger's task, with two checks in the order written and no cost: of
// their own, staged as taskHasCheck stages one.
func (w *world) taskHasTwoChecks(task, first, second string) error {
	return w.stagedChecks(task, fmt.Sprintf("{ run: %q }", first), fmt.Sprintf("{ run: %q }", second))
}

// A script at the path in the scratch repository that writes the recording
// check's file when it runs, whatever its arguments: a check that calls it
// ran exactly when the file is there.
func (w *world) recordingScript(path string) error {
	script := "#!/bin/sh\nprintf 'ran\\n' > " + quote(filepath.Join(w.dir, recordingCheckFile)) + "\n"
	if err := w.writeScript(path, script); err != nil {
		return err
	}
	// A hook check can execute only scripts included in the proposal.
	return w.git("add", "--", path)
}

// A script at the path in the scratch repository that writes the arguments
// it is given, one a line, to a file in the support folder named after it
// (scriptWasGiven reads them back).
func (w *world) argumentsScript(path string) error {
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + quote(w.argumentsFile(path)) + "\n"
	return w.writeScript(path, script)
}

func (w *world) argumentsFile(script string) string {
	return filepath.Join(w.support, filepath.Base(script)+".args")
}

// The kind's run.select is the command, {pattern} standing for the selection.
func (w *world) kindRunsSelection(kind, command string) error {
	if got := w.testsKind(); got != kind {
		return fmt.Errorf("the scratch config's kind of named tests is %q, not %q", got, kind)
	}
	w.config.runSelect = command
	return w.writeConfig()
}

// Whether the arguments script was given the argument, as one of its own,
// the last time it ran.
func (w *world) scriptWasGiven(script, arg string, want bool) error {
	text, err := os.ReadFile(w.argumentsFile(script))
	if err != nil {
		return fmt.Errorf("%s did not run: %w\n%s", script, err, w.report())
	}
	args := strings.Split(strings.TrimSuffix(string(text), "\n"), "\n")
	if slices.Contains(args, arg) != want {
		return fmt.Errorf("%s was given %q: %t, not %t\n%s", script, args, !want, want, w.report())
	}
	return nil
}

// The file, in the scratch repository, that the recording step writes.
const recordingStepFile = "step-ran"

// The file, in the scratch repository, that the recording check writes, and
// the check.
const recordingCheckFile = "check-ran"

var recordingCheck = "printf 'ran\\n' > " + recordingCheckFile

// The file, in the scratch repository, that the counting check appends a line
// to each time it runs.
const countingCheckFile = "check-runs"

// The counting check, in the mode given (run or fails): it appends a line to
// its file, then exits 3, so it fails as a run: and passes as a fails:.
func countingCheck(mode string) string {
	return fmt.Sprintf("{ %s: %q }", mode, "printf 'ran\\n' >> "+countingCheckFile+"; exit 3")
}

// A check of the ledger's that says cost: static, which its command alone
// would not make it, as the scratch config has no static patterns.
func staticCheck(command string) string { return fmt.Sprintf("{ run: %q, cost: static }", command) }

// The ledger's task with these checks, its other tasks as they were, staged:
// the commit-msg hook reads the ledger as the commit will hold it. A task the
// ledger does not have is added after the others. The stealth mode's ledger,
// in the git folder, is only written.
func (w *world) stagedChecks(task string, checks ...string) error {
	i := slices.IndexFunc(w.ledger, func(t ledgerTask) bool { return t.id == task })
	if i < 0 {
		w.ledger = append(w.ledger, ledgerTask{id: task})
		i = len(w.ledger) - 1
	}
	w.ledger[i].checks = checks
	if err := w.write(w.data(w.ledgerPath()), w.ledgerText()); err != nil {
		return err
	}
	if w.dataDir != "" {
		// The stealth mode's ledger, in the git folder, which git never stages.
		return nil
	}
	return w.git("add", "--", w.ledgerPath())
}

func (w *world) taskChecksAre(value string) error {
	on := value == "true"
	w.config.taskChecks = &on
	return w.writeConfig()
}

func (w *world) checkTimeoutIs(seconds int) error {
	w.config.checkTimeout = seconds
	return w.writeConfig()
}

func (w *world) statusesAre(list string) error {
	w.config.statuses = strings.Split(list, ", ")
	return w.writeConfig()
}

// The people file the config names, people.yaml beside the config, is not
// there.
func (w *world) peopleFileMissing() error {
	return os.Remove(filepath.Join(w.dir, w.data("people.yaml")))
}

func (w *world) groupsKeyIs(key string) error {
	w.config.groupsKey = key
	return w.writeConfig()
}

// The registry at its default path gives the group to the owner under key,
// and holds one unowned item of that group: a registry read for its owners
// anywhere but key finds the group unlisted. The owner is made one of the
// people, so that owning the group is no problem of its own.
func (w *world) registryGroupOwner(group, owner, key string) error {
	if err := w.write("people.yaml", "- someone\n- "+owner+"\n"); err != nil {
		return err
	}
	return w.write(startingRegistry, fmt.Sprintf(
		"%s: { %s: %s }\nitems:\n  - { id: W-1, title: One, phase: %s, owner: null, status: todo, depends_on: [] }\n",
		key, group, owner, group))
}

// The registry at its default path lists no group under its groups key and
// holds one unowned item of the group: an item whose group it does not list.
func (w *world) registryUnlistedGroup(item, group string) error {
	key := w.config.groupsKey
	if key == "" {
		key = "phases"
	}
	return w.write(startingRegistry, fmt.Sprintf(
		"%s: {}\nitems:\n  - { id: %s, title: %s, phase: %s, owner: null, status: todo, depends_on: [] }\n",
		key, item, item, group))
}

// A feature file under features/ with one live scenario, which the config's
// scenario kind (with a smoke set) reads, staged, so a commit made next adds
// it, as a feat adds the scenario it names.
func (w *world) featureFile(file, id string) error {
	if w.scenarioFiles == nil {
		w.scenarioFiles = map[string]string{}
	}
	w.scenarioFiles[id] = file
	path := filepath.Join("features", file)
	if err := w.write(path, featureText(file, id)); err != nil {
		return err
	}
	if err := w.git("add", "--", path); err != nil {
		return err
	}
	w.config.smoke = true
	return w.writeConfig()
}

// A feature file under features/ with one @wip scenario, staged, as a spec
// written before its behaviour is.
func (w *world) wipFeatureFile(file, id string) error {
	path := filepath.Join("features", file)
	text := fmt.Sprintf("Feature: %s\n\n  %s @wip\n  Scenario: %s runs\n    When it runs\n", file, id, id)
	if err := w.write(path, text); err != nil {
		return err
	}
	if err := w.git("add", "--", path); err != nil {
		return err
	}
	w.config.smoke = true
	return w.writeConfig()
}

// The text of a feature file with one live scenario, named after it.
func featureText(file, id string) string {
	return fmt.Sprintf("Feature: %s\n\n  %s\n  Scenario: %s runs\n    When it runs\n", file, id, id)
}

// A feature file under features/ with one live scenario, committed as the
// feat that adds it, with whatever else the working tree holds.
func (w *world) committedFeatureFile(file, id string) error {
	if w.scenarioFiles == nil {
		w.scenarioFiles = map[string]string{}
	}
	w.scenarioFiles[id] = file
	if err := w.write(filepath.Join("features", file), featureText(file, id)); err != nil {
		return err
	}
	return w.commit("feat: add the scenario " + id)
}

// The kind's one range check is the built-in moves rule, leaving alone the
// types the comma-separated list names.
func (w *world) movesRule(types string) error {
	m := &moves{}
	for _, t := range strings.Split(types, ",") {
		m.exceptTypes = append(m.exceptTypes, strings.TrimSpace(t))
	}
	w.config.moves = m
	return w.writeConfig()
}

// The scenario kind's one range check, a built-in one by name, leaving alone
// the types the comma-separated list names.
func (w *world) builtinRangeCheck(name, builtin, types string) error {
	if builtin != "moves" {
		return fmt.Errorf("itos has no built-in range check %q, only moves", builtin)
	}
	if err := w.movesRule(types); err != nil {
		return err
	}
	w.config.moves.name = name
	return w.writeConfig()
}

// A second kind of tests, whose adapter is a command, with a wip_tag written
// on it; nothing runs the command.
func (w *world) commandKindWipTag(name, tag string) error {
	w.config.commandKind = &commandKind{name: name, wipTag: tag}
	return w.writeConfig()
}

// A kind's id pattern, kept apart from the settings so that every rewrite of
// the config writes it, and a second step replaces the first.
func (w *world) kindHasIDPattern(kind, pattern string) error {
	if w.config.kindIDs == nil {
		w.config.kindIDs = map[string]string{}
	}
	w.config.kindIDs[kind] = pattern
	return w.writeConfig()
}

// The YAML of the kind's id: the pattern a scenario set, else the fallback.
func (w *world) kindID(kind, fallback string) string {
	if id, ok := w.config.kindIDs[kind]; ok {
		return fmt.Sprintf("%q", id)
	}
	return fallback
}

func (w *world) movesAllowRename(id, name string) error {
	if w.config.moves == nil {
		return errors.New("the kind's range check is not the moves rule")
	}
	w.config.moves.renames = append(w.config.moves.renames, [2]string{id, name})
	return w.writeConfig()
}

// The moves rule's code: the comma-separated paths of the code under test.
func (w *world) movesCode(paths string) error {
	if w.config.moves == nil {
		return errors.New("the kind's range check is not the moves rule")
	}
	w.config.moves.code = nil
	for _, p := range strings.Split(paths, ",") {
		w.config.moves.code = append(w.config.moves.code, strings.TrimSpace(p))
	}
	return w.writeConfig()
}

// Each text in double quotes, as YAML reads it.
func yamlQuoted(texts []string) []string {
	out := make([]string, len(texts))
	for i, t := range texts {
		out[i] = fmt.Sprintf("%q", t)
	}
	return out
}

// A feature file under features/ with one @wip scenario, committed as the
// test commit that specifies it, with whatever else the working tree holds.
func (w *world) committedWipFeatureFile(file, id string) error {
	if w.scenarioFiles == nil {
		w.scenarioFiles = map[string]string{}
	}
	w.scenarioFiles[id] = file
	text := fmt.Sprintf("Feature: %s\n\n  %s @wip\n  Scenario: %s runs\n    When it runs\n", file, id, id)
	if err := w.write(filepath.Join("features", file), text); err != nil {
		return err
	}
	return w.commit("test: specify the scenario " + id + "\n\nTask: T-001\n")
}

// A live scenario written at the end of a feature file under features/,
// the file made when it has none, staged.
func (w *world) stageNewLiveScenario(id, file string) error {
	if w.scenarioFiles == nil {
		w.scenarioFiles = map[string]string{}
	}
	w.scenarioFiles[id] = file
	path := filepath.Join("features", file)
	text, err := os.ReadFile(filepath.Join(w.dir, path))
	if errors.Is(err, os.ErrNotExist) {
		text, err = []byte("Feature: "+file+"\n"), nil
	}
	if err != nil {
		return err
	}
	block := fmt.Sprintf("\n  %s\n  Scenario: %s runs\n    When it runs\n", id, id)
	if err := w.write(path, string(text)+block); err != nil {
		return err
	}
	return w.git("add", "--", path)
}

// An edit of a scenario's text: its steps changed, or its name.
type scenarioEdit func(text, id string) string

// dropWip takes the @wip tag off the scenario's tag line, bringing it live.
func dropWip(text, id string) string {
	return strings.Replace(text, "  "+id+" @wip\n", "  "+id+"\n", 1)
}

// addWip writes @wip on the scenario's tag line, setting it aside.
func addWip(text, id string) string {
	return strings.Replace(text, "  "+id+"\n", "  "+id+" @wip\n", 1)
}

// removeScenario takes out the scenario's block, the last of its file, and
// the blank line above it.
func removeScenario(text, id string) string {
	before, _, _ := strings.Cut(text, "\n  "+id+"\n")
	return before
}

func changeSteps(text, id string) string {
	return strings.Replace(text, "    When it runs\n", "    When it runs twice\n", 1)
}

func rename(name string) scenarioEdit {
	return func(text, id string) string {
		return strings.Replace(text, "Scenario: "+id+" runs\n", "Scenario: "+name+"\n", 1)
	}
}

// The feature file holding the scenario, edited in the working tree.
func (w *world) editScenario(id string, edit scenarioEdit) (string, error) {
	file, ok := w.scenarioFiles[id]
	if !ok {
		return "", fmt.Errorf("no feature file has the scenario %s", id)
	}
	path := filepath.Join("features", file)
	text, err := os.ReadFile(filepath.Join(w.dir, path))
	if err != nil {
		return "", err
	}
	changed := edit(string(text), id)
	if changed == string(text) {
		return "", fmt.Errorf("the edit left %s as it was", path)
	}
	return path, w.write(path, changed)
}

// The scenario's feature file, edited, staged alone.
func (w *world) stageScenarioEdit(id string, edit scenarioEdit) error {
	path, err := w.editScenario(id, edit)
	if err != nil {
		return err
	}
	return w.git("add", "--", path)
}

// The scenario taken out of its feature file, which is deleted, and written
// unchanged in a new one under another header, both staged.
func (w *world) stageScenarioMove(id, to string) error {
	file, ok := w.scenarioFiles[id]
	if !ok {
		return fmt.Errorf("no feature file has the scenario %s", id)
	}
	from := filepath.Join("features", file)
	text, err := os.ReadFile(filepath.Join(w.dir, from))
	if err != nil {
		return err
	}
	_, block, found := strings.Cut(string(text), "\n\n")
	if !found {
		return fmt.Errorf("%s has no scenario after its header", from)
	}
	if err := w.write(filepath.Join("features", to), "Feature: "+to+"\n\n"+block); err != nil {
		return err
	}
	if err := w.git("rm", "-q", "--", from); err != nil {
		return err
	}
	w.scenarioFiles[id] = to
	return w.git("add", "--", filepath.Join("features", to))
}

// An edit of a feature file's header: the free text under its Feature line
// (a line written right below it, the file's own having none), the name on
// that line, or its Background (one written above the first scenario).
func changeDescription(text string) string {
	return featureLine.ReplaceAllString(text, "$0  What it covers, put another way.\n")
}

func renameFeature(text string) string {
	return featureLine.ReplaceAllString(text, "${1}, renamed\n")
}

func changeBackground(text string) string {
	return strings.Replace(text, "\n\n", "\n\n  Background:\n    Given it is set up\n\n", 1)
}

// featureLine is a feature file's Feature line, its name in the group.
var featureLine = regexp.MustCompile(`(?m)^(Feature: .*)\n`)

// The feature file under features/, edited in the working tree and staged
// alone.
func (w *world) stageFeatureEdit(file string, edit func(string) string) error {
	path := filepath.Join("features", file)
	text, err := os.ReadFile(filepath.Join(w.dir, path))
	if err != nil {
		return err
	}
	changed := edit(string(text))
	if changed == string(text) {
		return fmt.Errorf("the edit left %s as it was", path)
	}
	if err := w.write(path, changed); err != nil {
		return err
	}
	return w.git("add", "--", path)
}

// A commit naming the task whose one change is the edit of the scenario:
// its steps changed, or @wip written on it.
func (w *world) commitEditing(edit scenarioEdit) func(message, task, id string) error {
	return func(message, task, id string) error {
		if _, err := w.editScenario(id, edit); err != nil {
			return err
		}
		return w.commit(message + "\n\nTask: " + task + "\n")
	}
}

// The smoke set holds the one scenario, under the feature file it is in.
func (w *world) smokeSetLists(id string) error {
	file, ok := w.scenarioFiles[id]
	if !ok {
		return fmt.Errorf("no feature file has the scenario %s", id)
	}
	return w.write("features/smoke.yaml", fmt.Sprintf(
		"- file: %s\n  scenarios: [{ id: %q, why: the one listed }]\n", file, id))
}

// The smoke set holds the one scenario, and the config a scenario kind that
// reads it; both committed, so the index holds them as HEAD does.
func (w *world) committedSmokeSet(id string) error {
	if err := w.smokeSetLists(id); err != nil {
		return err
	}
	w.config.smoke = true
	if err := w.writeConfig(); err != nil {
		return err
	}
	return w.commit("test: list the smoke set")
}

// The smoke set lists each scenario under the feature file it is in, written
// to the working tree and, when staged is true, staged.
func (w *world) smokeSetListing(staged bool, ids ...string) error {
	var b strings.Builder
	for _, id := range ids {
		file, ok := w.scenarioFiles[id]
		if !ok {
			return fmt.Errorf("no feature file has the scenario %s", id)
		}
		fmt.Fprintf(&b, "- file: %s\n  scenarios: [{ id: %q, why: the one listed }]\n", file, id)
	}
	if err := w.write("features/smoke.yaml", b.String()); err != nil {
		return err
	}
	if !staged {
		return nil
	}
	return w.git("add", "--", "features/smoke.yaml")
}

func (w *world) smokeEveryFileIs(value string) error {
	every := value == "true"
	w.config.smokeEveryFile = &every
	return w.writeConfig()
}

// The scratch config's kind is written without tag_prefix, so the kind takes
// itos's default.
func (w *world) noTagPrefix() error {
	w.config.noTagPrefix = true
	return w.writeConfig()
}

func (w *world) folder(path string) error {
	return os.MkdirAll(filepath.Join(w.dir, path), 0o755)
}

func (w *world) hooksBinIs(bin string) error {
	w.config.hooksBin = bin
	return w.writeConfig()
}

func (w *world) costStaticIs(pattern string) error {
	w.config.costStatic = []string{pattern}
	return w.writeConfig()
}

func (w *world) keepWrittenOrderIs(value string) error {
	on := value == "true"
	w.config.keepWrittenOrder = &on
	return w.writeConfig()
}

func (w *world) coversIs(step, pattern string) error {
	w.config.covers = append(w.config.covers, cover{step, pattern})
	return w.writeConfig()
}

func (w *world) nightlyOnlyIs(command string) error {
	w.config.nightlyOnly = []string{command}
	return w.writeConfig()
}

func (w *world) configSets(key, value string) error {
	w.config.settings = append(w.config.settings, setting{key: key, value: value})
	return w.writeConfig()
}

// The value is written as YAML, not quoted: [] is an empty list, .nan and 0
// numbers, where the config sets would write the strings "[]", ".nan" and "0".
func (w *world) configSetsYAML(key, value string) error {
	w.config.settings = append(w.config.settings, setting{key: key, value: value, yaml: true})
	return w.writeConfig()
}

// CI's one step runs the kind's named tests. The kind has a feature file with
// two live scenarios, @ID-A-01 and @ID-A-02, and a smoke set of the second, so
// a push's run selects the smoke set and what a check adds to it.
func (w *world) ciStepsRunTests(kind string) error {
	if w.scenarioFiles == nil {
		w.scenarioFiles = map[string]string{}
	}
	w.scenarioFiles["@ID-A-01"], w.scenarioFiles["@ID-A-02"] = "a.feature", "a.feature"
	feature := "Feature: A\n\n  @ID-A-01\n  Scenario: One\n    When one runs\n\n" +
		"  @ID-A-02\n  Scenario: Two\n    When two runs\n"
	if err := w.write("features/a.feature", feature); err != nil {
		return err
	}
	if err := w.write("features/smoke.yaml",
		"- file: a.feature\n  scenarios: [{ id: \"@ID-A-02\", why: the one listed }]\n"); err != nil {
		return err
	}
	w.config.ciTests = kind
	return w.writeConfig()
}

// A check written as this command is read back as the kind's smoke run, the
// run of exactly its smoke set (as: smoke). The kind is the one CI runs.
func (w *world) recognizesSmokeRun(kind, command string) error {
	if kind != w.config.ciTests {
		return fmt.Errorf("the CI steps run the kind %q, not %q", w.config.ciTests, kind)
	}
	w.config.smokeRuns = append(w.config.smokeRuns, command)
	return w.writeConfig()
}

// The smoke set lists no file, so a push selects only what its commits name.
func (w *world) emptySmokeSet() error {
	return w.write("features/smoke.yaml", "[]\n")
}

func (w *world) ciStepsAre(steps ...string) error {
	w.config.ciSteps = steps
	return w.writeConfig()
}

func (w *world) nightlyStepsAre(steps ...string) error {
	w.config.nightlySteps = steps
	return w.writeConfig()
}

func (w *world) headerLintIs(command string) error {
	w.config.headerLintCommand = command
	return w.writeConfig()
}

func (w *world) builtinHeaderLint() error {
	w.config.headerLintBuiltin = true
	return w.writeConfig()
}

func (w *world) stopAtFirstFailureIs(value string) error {
	stop := value == "true"
	w.config.stopAtFirst = &stop
	return w.writeConfig()
}

func (w *world) registryIs(path string) error {
	w.config.registry = path
	return w.writeConfig()
}

// The repository's one work registry is at path, with one unowned item of
// phase 1: the registry it started with is removed when it is elsewhere, so
// nothing is left where itos would otherwise look. The working tree and the
// index both hold it, so what reads the staged tree reads it too.
func (w *world) registryAt(path, item, status string) error {
	if path != startingRegistry {
		if err := os.Remove(filepath.Join(w.dir, startingRegistry)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := w.workingRegistry(path, item, status); err != nil {
		return err
	}
	return w.git("add", "-A", "--", path, startingRegistry)
}

// The registry at path holds one unowned item of phase 1, in the working tree
// alone: nothing is staged.
func (w *world) workingRegistry(path, item, status string) error {
	return w.workingRegistryOwned(path, item, "null", status)
}

// The registry at path holds one item of phase 1, a group nobody owns, its
// owner written as YAML, in the working tree alone.
func (w *world) workingRegistryOwned(path, item, owner, status string) error {
	return w.write(path, fmt.Sprintf(
		"phases: { 1: null }\nitems:\n  - { id: %s, title: %s, phase: 1, owner: %s, status: %s, depends_on: [] }\n",
		item, item, owner, status))
}

// A folder of the scenario's support folder first on the PATH itos and its
// hooks run with, made and put there once, for the programs a scenario
// stands in.
func (w *world) binOnPath() (string, error) {
	bin := filepath.Join(w.support, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		return "", err
	}
	path := "PATH=" + bin + string(os.PathListSeparator) + w.basePath()
	if !slices.Contains(w.vars, path) {
		w.vars = append(w.vars, path)
	}
	return bin, nil
}

// Every identity lookup fails: the scratch config names no work.identity, so
// its provider is github, and the gh first on the PATH is signed out,
// answering nothing and exiting 4 to anything asked, as gh does (gh.exe on
// windows, which would otherwise find the runner's own gh).
func (w *world) noIdentity() error {
	bin, err := w.binOnPath()
	if err != nil {
		return err
	}
	script := "#!/bin/sh\necho 'not logged in' >&2\nexit 4\n"
	return w.writeProgram(filepath.Join(bin, "gh"), script)
}

// lateAnswer is how long the gh that never answers takes to answer: far past
// the bound itos gives gh (5 s, bug 46), and short enough that an itos that
// waited for it shows as a red run, not a hung one.
const lateAnswer = 30

// The gh first on the PATH does not answer within itos's bound: asked
// anything, it sleeps lateAnswer seconds, then answers the people file's
// first login as the account it is signed in as. An itos that waited for it
// would take the item for that person; one that gives up on it in time
// kills it, and its sleep with it (gh.exe on windows, as noIdentity's).
func (w *world) ghNeverAnswers() error {
	bin, err := w.binOnPath()
	if err != nil {
		return err
	}
	people := filepath.ToSlash(filepath.Join(w.dir, w.data("people.yaml")))
	script := fmt.Sprintf("#!/bin/sh\nsleep %d\nsed -n '1s/^- *//p' %s\n", lateAnswer, quote(people))
	return w.writeProgram(filepath.Join(bin, "gh"), script)
}

// The gh first on the PATH is signed in as login, answering it to anything
// asked (gh.exe on windows, as noIdentity's).
func (w *world) ghSignedInAs(login string) error {
	bin, err := w.binOnPath()
	if err != nil {
		return err
	}
	return w.writeProgram(filepath.Join(bin, "gh"), "#!/bin/sh\necho "+quote(login)+"\n")
}

// The people file the config names lists these logins, and no others.
func (w *world) peopleAre(logins ...string) error {
	return w.write(w.data("people.yaml"), "- "+strings.Join(logins, "\n- ")+"\n")
}

// work's text proposal lists the item under "Can start now:", the section of
// the session's own items that can start, by its ID, the first word of its
// line.
func (w *world) proposesToStart(item string) error {
	in := false
	for _, line := range strings.Split(w.stdout, "\n") {
		switch {
		case line == "Can start now:":
			in = true
		case strings.TrimSpace(line) == "":
			in = false
		case in && strings.Fields(line)[0] == item:
			return nil
		}
	}
	return fmt.Errorf("itos does not propose %q to start\n%s", item, w.report())
}

// The registry at path holds these unowned items of phase 1, each with its
// status, in the working tree alone. At the starting registry's path they
// are the work steps' lines too, so an item a later step adds joins them
// rather than replacing them (slice 79).
func (w *world) workingRegistryItems(path string, items [][2]string) error {
	var lines []string
	for _, item := range items {
		lines = append(lines, fmt.Sprintf("  - { id: %s, title: %s, phase: 1, owner: null, status: %s, depends_on: [] }\n",
			item[0], item[0], item[1]))
	}
	if filepath.Clean(path) == w.data(startingRegistry) {
		w.registryLines = append(w.registryLines, lines...)
	}
	return w.write(path, "phases: { 1: null }\nitems:\n"+strings.Join(lines, ""))
}

// The same registry, staged, with the starting one's removal when it moved.
func (w *world) stagedRegistryAt(path, item, status string) error {
	return w.registryAt(path, item, status)
}

// The same registry, committed past the hooks.
func (w *world) committedRegistryAt(path, item, status string) error {
	if err := w.registryAt(path, item, status); err != nil {
		return err
	}
	return w.commit("docs: a registry")
}

// The scratch repository's itos.yaml with one more top-level key, staged.
func (w *world) stagedConfigKey(key string) error {
	if err := w.writeConfig(); err != nil {
		return err
	}
	text, err := os.ReadFile(filepath.Join(w.dir, "itos.yaml"))
	if err != nil {
		return err
	}
	if err := w.write("itos.yaml", string(text)+key+": true\n"); err != nil {
		return err
	}
	return w.git("add", "--", "itos.yaml")
}

// The ledger's one task with one more key, staged.
func (w *world) stagedLedgerKey(task, key string) error {
	if err := w.write("tasks/phase-1.yaml",
		fmt.Sprintf("- { id: %s, type: chore, title: Tidy, %s: Tidy }\n", task, key)); err != nil {
		return err
	}
	return w.git("add", "--", "tasks/phase-1.yaml")
}

// When steps.

// itos with these arguments, in the scratch repository.
func (w *world) itos(args ...string) error { return w.itosIn(w.dir, args...) }

// itos run in the folder dir.
func (w *world) itosIn(dir string, args ...string) error {
	w.lastCommand = strings.Join(args, " ")
	w.markRun()
	return w.run(dir, w.bin, args...)
}

// A program run in the folder dir, its exit code and output what the Then
// steps read.
func (w *world) run(dir, program string, args ...string) error {
	return w.runWith(dir, nil, program, args...)
}

// A program run in the folder dir with stdin on its standard input (none
// when nil), as run.
func (w *world) runWith(dir string, stdin io.Reader, program string, args ...string) error {
	if os.Getenv("ITOS_FEATURE_DRIVER") == "in-process" && filepath.Clean(program) == filepath.Clean(w.bin) {
		return w.runInProcess(dir, stdin, args...)
	}
	cmd := exec.Command(program, args...)
	cmd.Dir = dir
	cmd.Env = w.env()
	cmd.Stdin = stdin
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	w.stdout, w.stderr = stdout.String(), stderr.String()
	var exit *exec.ExitError
	switch {
	case err == nil:
		w.exit = 0
	case errors.As(err, &exit):
		w.exit = exit.ExitCode()
	default:
		return fmt.Errorf("running %s: %w", program, err)
	}
	return nil
}

// unescapeQuoted is a step's quoted text with its escapes read: \" a quote,
// \\ a backslash, a backslash before anything else kept as written.
func unescapeQuoted(text string) string {
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		if text[i] == '\\' && i+1 < len(text) && (text[i+1] == '"' || text[i+1] == '\\') {
			i++
		}
		b.WriteByte(text[i])
	}
	return b.String()
}

func (w *world) commitMsgHook(message string) error {
	file := filepath.Join(w.support, "COMMIT_EDITMSG")
	if err := os.WriteFile(file, []byte(message), 0o644); err != nil {
		return err
	}
	return w.itos("hook", "commit-msg", file)
}

// Then steps.

func (w *world) output() string { return w.stdout + w.stderr }

// report is what a failing step quotes of the last run, each stream between
// the workflow commands that stop GitHub reading commands and resume it, so
// an annotation itos printed in a failing scenario is not issued by this
// repository's CI (slice 198).
func (w *world) report() string {
	return fmt.Sprintf("exit %d\n--- stdout\n%s--- stderr\n%s", w.exit, quotedStream(w.stdout), quotedStream(w.stderr))
}

func (w *world) exitsWith(code int) error {
	if w.exit != code {
		return fmt.Errorf("itos exited %d, not %d\n%s", w.exit, code, w.report())
	}
	return nil
}

// goQuoted is a quoted text whose backslash escapes a step reads as Go's (goEscapes), so a feature
// file holds a form feed or a no-break space as \f or \u00a0 where an editor would not keep it.
const goQuoted = `"((?:[^"\\]|\\.)*)"`

// goEscapes is the body of a quoted text read as the body of a Go string literal.
func goEscapes(body string) (string, error) {
	text, err := strconv.Unquote(`"` + body + `"`)
	if err != nil {
		return "", fmt.Errorf("the text %q is no Go string literal's body: %w", body, err)
	}
	return text, nil
}

func (w *world) outputSays(text string) error {
	if !strings.Contains(w.output(), text) {
		return fmt.Errorf("the output does not say %q\n%s", text, w.report())
	}
	return nil
}

// outputSaysFolded is outputSays over the output with every run of white
// space, line breaks included, read as one space: help wraps its lines.
func (w *world) outputSaysFolded(text string) error {
	if !strings.Contains(strings.Join(strings.Fields(w.output()), " "), text) {
		return fmt.Errorf("the output does not say %q, whatever its line breaks\n%s", text, w.report())
	}
	return nil
}

func (w *world) outputDoesNotSay(text string) error {
	if strings.Contains(w.output(), text) {
		return fmt.Errorf("the output says %q\n%s", text, w.report())
	}
	return nil
}

// outputDoesNotSayFolded is outputDoesNotSay over the output folded as
// outputSaysFolded folds it, so a phrase help wrapped over two lines is found.
func (w *world) outputDoesNotSayFolded(text string) error {
	if strings.Contains(strings.Join(strings.Fields(w.output()), " "), text) {
		return fmt.Errorf("the output says %q, whatever its line breaks\n%s", text, w.report())
	}
	return nil
}

func (w *world) outputNamesRule(rule string) error {
	if !strings.Contains(w.output(), "["+rule+"]") {
		return fmt.Errorf("the output does not name the rule [%s]\n%s", rule, w.report())
	}
	return nil
}

// Standard output is one JSON object whose valid is false: a report, not a
// crash's message, that says what it checked is not sound.
func (w *world) invalidJSONReport() error {
	var report struct {
		Valid *bool `json:"valid"`
	}
	if err := json.Unmarshal([]byte(w.stdout), &report); err != nil {
		return fmt.Errorf("the output is not JSON: %v\n%s", err, w.report())
	}
	if report.Valid == nil || *report.Valid {
		return fmt.Errorf("the JSON report's valid is not false\n%s", w.report())
	}
	return nil
}

// Standard output is one JSON object whose items list the item, by its id,
// with a title that is not empty: what a reader of the registry's titles
// asks work list --json for.
func (w *world) jsonListsItem(id string) error {
	var listing struct {
		Items []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(w.stdout), &listing); err != nil {
		return fmt.Errorf("the output is not JSON: %v\n%s", err, w.report())
	}
	for _, item := range listing.Items {
		if item.ID == id && strings.TrimSpace(item.Title) != "" {
			return nil
		}
	}
	return fmt.Errorf("the JSON's items do not list %s with a title\n%s", id, w.report())
}

// A line of the output names the task, as a word of its own, and gives it the
// status, as whole words: the status table's line for the task.
func (w *world) outputLists(task, status string) error {
	word := regexp.MustCompile(`(^|\s)` + regexp.QuoteMeta(status) + `(\s|$)`)
	for _, line := range strings.Split(w.output(), "\n") {
		if slices.Contains(strings.Fields(line), task) && word.MatchString(line) {
			return nil
		}
	}
	return fmt.Errorf("the output does not list %s as %q\n%s", task, status, w.report())
}

// The counting check's file has one line a run.
func (w *world) countingCheckRan(times int) error {
	text, err := os.ReadFile(filepath.Join(w.dir, countingCheckFile))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if runs := strings.Count(string(text), "\n"); runs != times {
		return fmt.Errorf("the counting check ran %d times, not %d\n%s", runs, times, w.report())
	}
	return nil
}

func (w *world) rangeCheckStartedAtFirst() error {
	text, err := os.ReadFile(filepath.Join(w.support, "range-from"))
	if err != nil {
		return fmt.Errorf("the range check did not run: %w\n%s", err, w.report())
	}
	if got := strings.TrimSpace(string(text)); got != w.commits[0] {
		return fmt.Errorf("the range check started at %q, not the first commit %s\n%s", got, w.commits[0], w.report())
	}
	return nil
}

// The commands the recording shell was given, one a line.
func (w *world) shellLog() ([]string, error) {
	text, err := os.ReadFile(filepath.Join(w.support, "shell-log"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return strings.Split(strings.TrimSuffix(string(text), "\n"), "\n"), err
}

func (w *world) recordingShellRan(command string) error {
	log, err := w.shellLog()
	if err != nil {
		return err
	}
	for _, line := range log {
		if line == command {
			return nil
		}
	}
	return fmt.Errorf("the recording shell did not run %q; it ran %q\n%s", command, log, w.report())
}

// The range check is the only command that names the file it records to.
func (w *world) recordingShellRanRangeCheck() error {
	log, err := w.shellLog()
	if err != nil {
		return err
	}
	file := quote(filepath.Join(w.support, "range-from"))
	for _, line := range log {
		if strings.Contains(line, file) {
			return nil
		}
	}
	return fmt.Errorf("the recording shell did not run the range check; it ran %q\n%s", log, w.report())
}

func (w *world) recordingCheckRan(want bool) error {
	_, err := os.Stat(filepath.Join(w.dir, recordingCheckFile))
	ran := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if ran != want {
		return fmt.Errorf("the recording check ran: %t, not %t\n%s", ran, want, w.report())
	}
	return nil
}

// The file, from the repository's top, is there and nowhere names the
// text.
func (w *world) fileDoesNotName(path, name string) error {
	text, err := os.ReadFile(filepath.Join(w.dir, path))
	if err != nil {
		return fmt.Errorf("%s cannot be read: %w\n%s", path, err, w.report())
	}
	if strings.Contains(string(text), name) {
		return fmt.Errorf("%s names %q:\n%s", path, name, text)
	}
	return nil
}

func (w *world) recordingStepRan(want bool) error {
	_, err := os.Stat(filepath.Join(w.dir, recordingStepFile))
	ran := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if ran != want {
		return fmt.Errorf("the recording step ran: %t, not %t\n%s", ran, want, w.report())
	}
	return nil
}
