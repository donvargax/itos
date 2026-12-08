// Package budget holds the self-test of the mutation budget of q-41 and q-52 (T-131, a Go test
// since T-143), proved through the real CI planner and driver: a push's code range runs
// proof.code.check, one freshly judged mutation site of its changed Go functions, and a nightly
// runs twenty over cmd and internal with a seed of its own and without strict coverage (q-54),
// then up to sixty of the Go functions changed since the last green nightly (ADR-0049, T-161),
// and neither plan runs any other mutation command. Mutation is report-only (T-342): no command
// asks for strict coverage. Each plan is this repository's own, whole,
// with only the configured shell replaced in a scratch config, so the driver dispatches every
// planned command to a fake that logs it (this test's own binary, TestMain), and nothing it names
// (itos-cc, the features, CI's other steps) runs. A provider that fails for another reason than a
// survivor, and one that cannot run, must still fail the run.
//
// All three commands run through tools/bin/nightly-survivors (T-341, T-342), so where a provider
// reports, the fake shell runs that program for real, by go run as the step does, around a fake
// provider: survivors alone pass a push's plan and the nightly's with a warning for each, and any
// other rule fails it, a stale exception beside a survivor among them.
//
// The changed-sites step's base is read by tools/bin/nightly-base, which the fake shell never
// runs, so the step as the plan dispatches it is also run by a real sh, with a fake gh first on
// the PATH and the mutation provider replaced by a fake that logs its arguments (this binary
// again): a green run found later than the step's floor, T-191's head (T-280), gives its head
// commit, and a green head the floor descends from, none found, gh failing or a head commit out
// of HEAD's history give the floor, said on stderr; a floor out of HEAD's history stops the step
// before the provider. Its paths are cmd and internal, as the other mutation commands' are:
// itos-cc leaves out a file only another OS builds itself (itos-cc#18).
package budget

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/donvargax/itos/v8/tools/selftest/scratch"
)

// The fake shell's variables: it is one while envFake is set, logs each command it is handed
// to the file envLog names, and fails a mutation command as envFail says.
const (
	envFake = "CI_MUTATION_FAKE_SHELL"
	envLog  = "CI_MUTATION_COMMANDS"
	envFail = "CI_MUTATION_FAIL"
	// envFailOnly narrows envFail to the mutation commands holding its text.
	envFailOnly = "CI_MUTATION_FAIL_ONLY"
	// envGh makes this binary, started as gh, a fake gh: "green <sha>" lists one green run at that commit,
	// "none" lists none, "fail" fails as a gh without access does.
	envGh = "CI_MUTATION_FAKE_GH"
	// envProvider makes this binary a fake itos-cc that logs its arguments to the file it names.
	envProvider = "CI_MUTATION_FAKE_PROVIDER"
	// envReport makes this binary a fake itos-cc that prints this report and exits 1.
	envReport = "CI_MUTATION_FAKE_REPORT"
)

const survivor = `{"rule":"mutation.survived","message":"a mutant of ci.Run survived","fix":"test it"}`

// reports are the reports a provider prints, by CI_MUTATION_FAIL's value.
var reports = map[string]string{
	"survivor": `{"schema":1,"ok":false,"problems":[` + survivor + `]}`,
	"flaky":    `{"schema":1,"ok":false,"problems":[{"rule":"mutation.flaky","message":"a flaky mutant"}]}`,
	"stale":    `{"schema":1,"ok":false,"problems":[` + survivor + `,{"rule":"mutation.exception-stale","message":"a stale exception"}]}`,
}

// TestMain is the fake shell when the driver starts this binary as one: it answers every
// command with exit 0, except a mutation command while CI_MUTATION_FAIL is set: a number exits
// with it, and the name of a report runs tools/bin/nightly-survivors around a fake provider that prints it.
func TestMain(m *testing.M) {
	if report := os.Getenv(envReport); report != "" {
		os.Stdout.WriteString(report)
		os.Exit(1)
	}
	if mode := os.Getenv(envGh); mode != "" && filepath.Base(os.Args[0]) == "gh" {
		fakeGh(mode)
	}
	if file := os.Getenv(envProvider); file != "" {
		line, _ := json.Marshal(os.Args[1:])
		if err := os.WriteFile(file, line, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(9)
		}
		os.Exit(0)
	}
	if os.Getenv(envFake) == "" {
		os.Exit(m.Run())
	}
	command := os.Args[len(os.Args)-1]
	line, _ := json.Marshal(map[string]string{"command": command})
	f, err := os.OpenFile(os.Getenv(envLog), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(9)
	}
	f.Write(append(line, '\n'))
	f.Close()
	fail := os.Getenv(envFail)
	if fail != "" && strings.Contains(command, "itos-cc mutation") && strings.Contains(command, os.Getenv(envFailOnly)) {
		if report, ok := reports[fail]; ok {
			os.Exit(wrapper(report))
		}
		code, _ := strconv.Atoi(fail)
		os.Exit(code)
	}
	os.Exit(0)
}

// wrapper runs the survivors' wrapper as the steps do around a fake provider printing report, and
// gives its exit code.
func wrapper(report string) int {
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 9
	}
	cmd := exec.Command("go", "run", "./tools/bin/nightly-survivors", "--", self)
	cmd.Env = append(os.Environ(), envReport+"="+report)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode()
		}
		fmt.Fprintln(os.Stderr, err)
		return 9
	}
	return 0
}

// fakeGh answers gh run list --json databaseId,headSha,createdAt as mode says, and exits.
func fakeGh(mode string) {
	if len(os.Args) < 3 || os.Args[1] != "run" || os.Args[2] != "list" {
		fmt.Fprintf(os.Stderr, "fake gh: unexpected %v\n", os.Args[1:])
		os.Exit(9)
	}
	switch {
	case mode == "fail":
		os.Stderr.WriteString("HTTP 401: Bad credentials (https://api.github.com/graphql)\n")
		os.Exit(1)
	case mode == "none":
		os.Stdout.WriteString("[]\n")
	case strings.HasPrefix(mode, "green "):
		fmt.Printf(`[{"databaseId":4242,"headSha":%q,"createdAt":"2026-10-08T11:49:36Z"}]`+"\n", strings.TrimPrefix(mode, "green "))
	default:
		os.Exit(9)
	}
	os.Exit(0)
}

// answer is what itos ci run --json says, as much as this test reads.
type answer struct {
	OK       bool `json:"ok"`
	FailedAt struct {
		Step     string `json:"step"`
		Code     int    `json:"code"`
		Problems []struct {
			Rule string `json:"rule"`
		} `json:"problems"`
	} `json:"failed_at"`
}

func TestSelftest(t *testing.T) {
	scratch.Gate(t)
	root := scratch.Root(t)
	dir, err := os.MkdirTemp(root, ".ci-mutation-budget-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	env := scratch.With(scratch.OutsideEnv(), "GIT_INDEX_FILE="+filepath.Join(dir, "index"))
	git := func(input string, args ...string) string {
		t.Helper()
		r := scratch.Run(root, env, input, scratch.Git(), args...)
		if r.Code != 0 {
			t.Fatalf("git %s failed:\n%s", strings.Join(args, " "), r.Output())
		}
		return strings.TrimSpace(r.Stdout)
	}

	// This repository's config with the fake as its shell.
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	policy, err := os.ReadFile(filepath.Join(root, "itos.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	shell := regexp.MustCompile(`(?m)^shell: .*$`)
	if !shell.Match(policy) {
		t.Fatal("itos.yaml has no shell: line to replace")
	}
	quoted, _ := json.Marshal([]string{self})
	config := filepath.Join(dir, "itos.yaml")
	if err := os.WriteFile(config, shell.ReplaceAll(policy, append([]byte("shell: "), quoted...)), 0o644); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(dir, "commands.jsonl")

	// failOnly narrows a failing provider to the mutation commands holding it; "" is every one.
	failOnly := ""

	// One run of tools/bin/itos with the fake shell: its exit code, its answer and every
	// itos-cc mutation command the plan dispatched, the plan's budget; dispatched is every command
	// it dispatched, in order, and logged what it wrote on stderr.
	var dispatched []string
	var logged string
	invocation := func(t *testing.T, fail string, args ...string) (int, answer, []string) {
		t.Helper()
		if err := os.WriteFile(log, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		name, argv := scratch.Program(filepath.Join(root, "tools", "bin", "itos"), args...)
		r := scratch.Run(root, scratch.With(env, "ITOS_CONFIG="+config, envLog+"="+log, envFake+"=1", envFail+"="+fail, envFailOnly+"="+failOnly), "", name, argv...)
		if r.Code < 0 {
			t.Fatalf("tools/bin/itos could not start:\n%s", r.Output())
		}
		logged = r.Stderr
		var a answer
		if err := json.Unmarshal([]byte(r.Stdout), &a); err != nil {
			t.Fatalf("itos %s said no JSON: %v\n%s", strings.Join(args, " "), err, r.Output())
		}
		data, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		var mutations []string
		dispatched = nil
		for _, line := range strings.Split(string(data), "\n") {
			var c struct{ Command string }
			if line == "" || json.Unmarshal([]byte(line), &c) != nil {
				continue
			}
			dispatched = append(dispatched, c.Command)
			if strings.Contains(c.Command, "itos-cc mutation") {
				mutations = append(mutations, c.Command)
			}
		}
		return r.Code, a, mutations
	}

	// Give the planner a real code-path range without moving HEAD, the shared index, or any
	// branch.
	git("", "read-tree", "HEAD")
	blob := git("ci mutation budget self-test\n", "hash-object", "-w", "--stdin")
	git("", "update-index", "--add", "--cacheinfo", "100644,"+blob+",internal/ci/ci.go")
	tree := git("", "write-tree")
	to := git("", "-c", "user.name=ci-mutation-budget", "-c", "user.email=selftest@localhost",
		"commit-tree", tree, "-p", "HEAD", "-m", "ci: mutation budget self-test range")
	from := git("", "rev-parse", "HEAD")

	expectedPush := "go run ./tools/bin/nightly-survivors -- tools/bin/pinned itos-cc mutation run --count 1 --since " + from + " --seed " + from + " --json cmd internal"
	const expectedNightly = `go run ./tools/bin/nightly-survivors -- tools/bin/pinned itos-cc mutation run --count 20 --seed "${GITHUB_RUN_ID:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}" --json cmd internal`
	// The changed sites' floor: T-191's head, which judged the slices refactor's last batch (T-280).
	const floor = "a9de53f62e7b6755a91f47d2780bdc2a827b94e4"
	const expectedChanged = `base=$(go run ./tools/bin/nightly-base -floor ` + floor + `) && go run ./tools/bin/nightly-survivors -- tools/bin/pinned itos-cc mutation run --since "$base" --count 60 --seed "${GITHUB_RUN_ID:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}" --json cmd internal`

	// A push: one fresh mutant of the range's changed Go functions, drawn by the range's start
	// (T-159), cmd and internal, and no other mutation command.
	t.Run("a push runs exactly the code proof", func(t *testing.T) {
		code, a, mutations := invocation(t, "", "ci", "run", from, to, "--json")
		if code != 0 || !a.OK {
			t.Fatalf("the push's CI driver did not pass with fake commands: exit %d", code)
		}
		if !slices.Equal(mutations, []string{expectedPush}) {
			t.Errorf("a push's CI must run exactly the code proof %s:\n%s", expectedPush, strings.Join(mutations, "\n"))
		}
	})

	// A nightly: twenty fresh mutants over cmd and internal, seeded by the run, not HEAD, with no
	// range, and no other mutation command over the whole tree: the only other is the changed sites' below.
	t.Run("the nightly runs exactly twenty mutants with a seed of its own", func(t *testing.T) {
		code, a, mutations := invocation(t, "", "ci", "run", "--nightly", "--json")
		if code != 0 || !a.OK {
			t.Fatalf("the nightly's CI driver did not pass with fake commands: exit %d", code)
		}
		whole := slices.DeleteFunc(slices.Clone(mutations), func(c string) bool { return c == expectedChanged })
		if !slices.Equal(whole, []string{expectedNightly}) {
			t.Errorf("the nightly must run exactly %s over the whole tree:\n%s", expectedNightly, strings.Join(mutations, "\n"))
		}
	})

	// And then sixty fresh mutants of the functions changed since the last green nightly, seeded
	// as the twenty are (T-161), after the twenty: the
	// nightly's two mutation commands, in that order, and no other. They are the last two commands
	// it runs (T-185), so a runner that shuts down during them costs only them.
	t.Run("the nightly judges sixty sites changed since the last green nightly", func(t *testing.T) {
		code, a, mutations := invocation(t, "", "ci", "run", "--nightly", "--json")
		if code != 0 || !a.OK {
			t.Fatalf("the nightly's CI driver did not pass with fake commands: exit %d", code)
		}
		if !slices.Equal(mutations, []string{expectedNightly, expectedChanged}) {
			t.Errorf("the nightly must run exactly\n%s\n%s\nnot:\n%s", expectedNightly, expectedChanged, strings.Join(mutations, "\n"))
		}
		if n := len(dispatched); n < 2 || !slices.Equal(dispatched[n-2:], []string{expectedNightly, expectedChanged}) {
			t.Errorf("the nightly's two mutation commands must be the last it runs, the twenty first:\n%s", strings.Join(dispatched, "\n"))
		}
	})

	// The changed-sites step itself, run by a real sh with a fake gh and a fake provider: what
	// base it hands itos-cc, and what it says about it. GITHUB_RUN_ID seeds it, as in the job.
	fakeBin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(fakeBin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(self, filepath.Join(fakeBin, "gh")); err != nil {
		t.Fatal(err)
	}
	providerLog := filepath.Join(dir, "provider.json")
	step := func(command, gh string) scratch.Result {
		os.Remove(providerLog)
		command = strings.Replace(command, "tools/bin/pinned itos-cc", "'"+self+"'", 1)
		return scratch.Run(root, scratch.With(env, "PATH="+fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"),
			envGh+"="+gh, envProvider+"="+providerLog, "GITHUB_RUN_ID=4321"), "", "sh", "-c", command)
	}
	changed := func(t *testing.T, gh string) (scratch.Result, []string) {
		t.Helper()
		r := step(expectedChanged, gh)
		if r.Code != 0 {
			t.Fatalf("the changed-sites step failed with gh %q: exit %d\n%s", gh, r.Code, r.Output())
		}
		data, err := os.ReadFile(providerLog)
		if err != nil {
			t.Fatalf("the step never ran the provider: %v\n%s", err, r.Output())
		}
		var args []string
		if err := json.Unmarshal(data, &args); err != nil {
			t.Fatal(err)
		}
		return r, args
	}
	providerArgs := func(base string) []string {
		return []string{"mutation", "run", "--since", base, "--count", "60", "--seed", "4321", "--json", "cmd", "internal"}
	}
	t.Run("the changed sites' base is the last green nightly's head commit", func(t *testing.T) {
		green := git("", "rev-parse", "HEAD~1")
		r, args := changed(t, "green "+green)
		if !slices.Equal(args, providerArgs(green)) {
			t.Errorf("the provider was handed %v, not %v", args, providerArgs(green))
		}
		if want := "the base is " + green + ", the head commit of the last green run of nightly.yml on main (run 4242, 2026-10-08T11:49:36Z), later than the floor " + floor; !strings.Contains(r.Stderr, want) {
			t.Errorf("the step does not say %q:\n%s", want, r.Output())
		}
	})

	t.Run("a green nightly the floor descends from leaves the base at the floor", func(t *testing.T) {
		green := git("", "rev-parse", floor+"~1")
		r, args := changed(t, "green "+green)
		if !slices.Equal(args, providerArgs(floor)) {
			t.Errorf("the provider was handed %v, not %v", args, providerArgs(floor))
		}
		if want := "the base is the floor " + floor + ", as the head commit of the last green run of nightly.yml on main (run 4242, 2026-10-08T11:49:36Z), " + green + ", is the floor or one of its ancestors"; !strings.Contains(r.Stderr, want) {
			t.Errorf("the step does not say %q:\n%s", want, r.Output())
		}
	})

	for _, c := range []struct{ name, gh, why string }{
		{"with no green nightly the changed sites are the floor's", "none", "no run of nightly.yml on main concluded success"},
		{"with gh failing the changed sites are the floor's", "fail", "gh run list failed: gh: exit status 1: HTTP 401: Bad credentials (https://api.github.com/graphql)"},
		{"with the green nightly out of reach the changed sites are the floor's", "green 0123456789abcdef0123456789abcdef01234567", "the last green run's head commit 0123456789abcdef0123456789abcdef01234567 is not in HEAD's history"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, args := changed(t, c.gh)
			if !slices.Equal(args, providerArgs(floor)) {
				t.Errorf("the provider was handed %v, not %v", args, providerArgs(floor))
			}
			if want := "no green nightly in reach (" + c.why + "); the base is the floor " + floor; !strings.Contains(r.Stderr, want) {
				t.Errorf("the step does not say %q:\n%s", want, r.Output())
			}
		})
	}

	t.Run("a floor out of HEAD's history stops the changed sites before the provider", func(t *testing.T) {
		const away = "0123456789abcdef0123456789abcdef01234567"
		r := step(strings.Replace(expectedChanged, floor, away, 1), "none")
		// go run exits 1 for nightly-base's usage error, exit 2.
		if r.Code != 1 {
			t.Errorf("the step exited %d, not 1:\n%s", r.Code, r.Output())
		}
		if _, err := os.Stat(providerLog); err == nil {
			t.Error("the provider ran without a base")
		}
		if want := "nightly-base: the floor " + away + " is not in HEAD's history: "; !strings.Contains(r.Stderr, want) {
			t.Errorf("the step does not say %q:\n%s", want, r.Output())
		}
	})

	// The seed as the nightly's sh expands it: GitHub's run id, so two runs of one commit draw
	// differently; by hand, the time.
	seed := regexp.MustCompile(`--seed ("[^"]*")`).FindStringSubmatch(expectedNightly)[1]
	seedArg := func(t *testing.T, vars ...string) string {
		t.Helper()
		r := scratch.Run(root, append([]string{"PATH=" + os.Getenv("PATH")}, vars...), "", "sh", "-c", "printf '%s' "+seed)
		if r.Code != 0 {
			t.Fatal(r.Stderr)
		}
		return r.Stdout
	}
	t.Run("the nightly's seed is GitHub's run id", func(t *testing.T) {
		if got := seedArg(t, "GITHUB_RUN_ID=1234"); got != "1234" {
			t.Errorf("the seed with GITHUB_RUN_ID=1234 is %q", got)
		}
	})
	t.Run("the nightly's seed by hand is the time", func(t *testing.T) {
		if got := seedArg(t); !regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ$`).MatchString(got) {
			t.Errorf("the seed with no run id is %q, not the time", got)
		}
	})

	// A survivor alone passes the push's plan, a warning on the run's page (T-342).
	t.Run("a survivor alone passes a push", func(t *testing.T) {
		code, a, mutations := invocation(t, "survivor", "ci", "run", from, to, "--json")
		if code != 0 || !a.OK {
			t.Errorf("a survivor alone did not pass the push's plan: exit %d, %+v\n%s", code, a, logged)
		}
		if !slices.Equal(mutations, []string{expectedPush}) {
			t.Errorf("the plan did not run the code proof:\n%s", strings.Join(mutations, "\n"))
		}
		if n := strings.Count(logged, "::warning::a mutant of ci.Run survived\n"); n != 1 {
			t.Errorf("%d warnings, not one for the survivor:\n%s", n, logged)
		}
	})

	// Any other rule fails the push at the code proof, its problem kept.
	t.Run("a failing provider blocks a push", func(t *testing.T) {
		code, a, _ := invocation(t, "flaky", "ci", "run", from, to, "--json")
		if code != 1 || a.OK || a.FailedAt.Step != expectedPush || len(a.FailedAt.Problems) == 0 || a.FailedAt.Problems[0].Rule != "mutation.flaky" {
			t.Errorf("a failing provider did not block CI at the code proof: exit %d, %+v\n%s", code, a, logged)
		}
	})

	// A provider that cannot run (itos-cc's exit 82: not Linux or macOS, no Git, a tool missing)
	// fails it too, never a pass.
	t.Run("a provider that cannot run blocks a push", func(t *testing.T) {
		code, a, _ := invocation(t, "82", "ci", "run", from, to, "--json")
		if code != 1 || a.FailedAt.Step != expectedPush || len(a.FailedAt.Problems) == 0 || a.FailedAt.Problems[0].Rule != "ci-code-proof" {
			t.Errorf("a provider that cannot run did not block CI: exit %d, %+v", code, a)
		}
	})

	// And the nightly's steps fail the night on any rule but survived alone: the twenty first, the
	// changed sites' alone.
	t.Run("a failing provider blocks the nightly", func(t *testing.T) {
		code, a, _ := invocation(t, "flaky", "ci", "run", "--nightly", "--json")
		if code != 1 || a.FailedAt.Step != expectedNightly || a.FailedAt.Code != 1 {
			t.Errorf("a failing nightly provider did not block: exit %d, %+v\n%s", code, a, logged)
		}
	})

	t.Run("a failing provider of the changed sites blocks the nightly", func(t *testing.T) {
		failOnly = "--since"
		defer func() { failOnly = "" }()
		code, a, _ := invocation(t, "flaky", "ci", "run", "--nightly", "--json")
		if code != 1 || a.FailedAt.Step != expectedChanged || a.FailedAt.Code != 1 {
			t.Errorf("a failing changed-sites provider did not block: exit %d, %+v\n%s", code, a, logged)
		}
	})

	t.Run("a stale exception beside a survivor blocks the nightly", func(t *testing.T) {
		failOnly = "--since"
		defer func() { failOnly = "" }()
		code, a, _ := invocation(t, "stale", "ci", "run", "--nightly", "--json")
		if code != 1 || a.FailedAt.Step != expectedChanged || a.FailedAt.Code != 1 {
			t.Errorf("a stale exception beside a survivor did not block: exit %d, %+v\n%s", code, a, logged)
		}
		if strings.Contains(logged, "::warning::") {
			t.Errorf("the failing step annotated its survivor:\n%s", logged)
		}
	})

	// A survivor alone in both steps passes the plan, a warning for each on the run's page and the
	// report still in its log (q-107).
	t.Run("a survivor alone passes the nightly", func(t *testing.T) {
		code, a, mutations := invocation(t, "survivor", "ci", "run", "--nightly", "--json")
		if code != 0 || !a.OK {
			t.Errorf("survivors alone did not pass the plan: exit %d, %+v\n%s", code, a, logged)
		}
		if !slices.Equal(mutations, []string{expectedNightly, expectedChanged}) {
			t.Errorf("the plan did not run both mutation commands:\n%s", strings.Join(mutations, "\n"))
		}
		if n := strings.Count(logged, "::warning::a mutant of ci.Run survived\n"); n != 2 {
			t.Errorf("%d warnings, not one a step's survivor:\n%s", n, logged)
		}
		if n := strings.Count(logged, reports["survivor"]); n != 2 {
			t.Errorf("%d reports in the log, not one a step's:\n%s", n, logged)
		}
	})
}
