package push

import (
	"errors"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/donvargax/itos/v8/internal/out"
	vcsfake "github.com/donvargax/itos/v8/internal/vcs/port/porttest"
)

func TestParseTo(t *testing.T) {
	for _, target := range []string{"main", "+topic"} {
		for _, args := range [][]string{{"--to", target, "--no-wait"}, {"--no-wait", "--to=" + target}} {
			c, err := Parse(args, false, false, "sub")
			want := CLI{Query: Query{To: target, NoWait: true, Origin: "sub"}}
			if err != nil || !reflect.DeepEqual(c, want) {
				t.Errorf("Parse(%v) = %+v, %v", args, c, err)
			}
		}
	}
	for args, says := range map[string]string{
		"--to":                  "needs a branch's name",
		"--to=":                 "needs a branch's name",
		"--to --no-wait":        "needs a branch's name",
		"--to +HEAD:main":       "not a refspec",
		"--ref +main":           "never forces",
		"--tag +v1":             "never forces",
		"--to HEAD:main":        "not a refspec",
		"--to main --to other":  "given twice",
		"--to main --tag v1":    "takes no --ready, --onto-main, --tag or --ref",
		"--to main --ref other": "takes no --ready, --onto-main, --tag or --ref",
		"--to main --ready":     "takes no --ready, --onto-main, --tag or --ref",
		"--to main --onto-main": "takes no --ready, --onto-main, --tag or --ref",
		"--to main --force":     "never forces",
		"--to main --no-verify": "skips the pre-push hook",
	} {
		_, err := Parse(strings.Fields(args), false, false, "")
		var usage out.UsageError
		if !errors.As(err, &usage) || !strings.Contains(err.Error(), says) {
			t.Errorf("Parse(%s) = %v, want %q", args, err, says)
		}
	}
}

func TestPushConfiguredMismatchWarnsAndLandsHEAD(t *testing.T) {
	for _, args := range [][]string{nil, {"-q"}, {"--json", "--no-wait"}} {
		f := onNewBranch(t)
		f.Tracking = map[string][2]string{"tidy": {"origin", "refs/heads/main"}}
		code, stdout, stderr, err := call(t, f, args...)
		head := f.head(t)
		if code != 0 || err != nil || f.origin() != head || head == mine ||
			f.Named["refs/heads/main"] != mine ||
			!strings.Contains(stderr, "Warning: local branch tidy tracks origin/main") ||
			!strings.Contains(stderr, "pushing HEAD to origin/main") {
			t.Errorf("push %v: exit %d, %v\n%s%s", args, code, err, stdout, stderr)
		}
		if len(args) > 1 {
			if r := reported(t, stdout); !r.OK || r.Outcome != "pushed" || r.Branch != "main" || r.Commit != head {
				t.Errorf("--json: %s", stdout)
			}
		}
		if args != nil && args[0] == "-q" && stdout != "" {
			t.Errorf("-q stdout: %s", stdout)
		}
	}
}

func TestPushToUsesOrdinaryRemoteAndOnlyHEAD(t *testing.T) {
	f := onNewBranch(t)
	f.Remote["upstream"] = &vcsfake.Remote{URL: "https://example.com/upstream.git", Refs: map[string]string{
		"refs/heads/old":         base,
		"refs/heads/release(v2)": up,
	}}
	f.Tracking = map[string][2]string{"tidy": {"upstream", "refs/heads/old"}}
	tracking := maps.Clone(f.Tracking)
	code, stdout, stderr, err := call(t, f, "--json", "--to", "release(v2)")
	head := f.head(t)
	r := reported(t, stdout)
	parents, _ := f.Parents(t.Context(), head)
	if code != 0 || err != nil || !r.OK || r.Remote != "upstream" || r.Branch != "release(v2)" || r.Commit != head ||
		!reflect.DeepEqual(parents, []string{up}) || f.Named["refs/heads/main"] != mine || !maps.Equal(tracking, f.Tracking) ||
		f.Remote["upstream"].Refs["refs/heads/release(v2)"] != head || f.Remote["upstream"].Refs["refs/heads/old"] != base || f.origin() != up ||
		!reflect.DeepEqual(f.pushed, [][]string{{head + ":refs/heads/release(v2)"}}) || len(f.leases) != 1 || f.leases[0] != nil ||
		!reflect.DeepEqual(f.atomic, []bool{false}) || stderr != "" {
		t.Errorf("exit %d, %v; report %+v; refs %v; pushed %v; leases %v\n%s%s", code, err, r, f.Named, f.pushed, f.leases, stdout, stderr)
	}
}

func TestPushToRecoveryKeepsQuotedDestination(t *testing.T) {
	f := repo(t)
	f.Remote["origin"].Refs["refs/heads/release(v2)"] = up
	f.History[1].Tree["mine.md"] = "conflict\n"
	code, stdout, stderr, err := call(t, f, "--to", "release(v2)")
	if code != policy || err != nil || stdout != "" || f.pushed != nil ||
		!strings.Contains(stderr, "the rebase onto origin/release(v2) stopped") ||
		!strings.Contains(stderr, "then itos push --to 'release(v2)' again") {
		t.Errorf("exit %d, %v\n%s%s", code, err, stdout, stderr)
	}
}

func TestPushToPlusDestinationUsesNonForcingRefspec(t *testing.T) {
	f := onNewBranch(t)
	f.Remote["origin"].Refs["refs/heads/+topic"] = up
	code, stdout, stderr, err := call(t, f, "--to", "+topic", "--no-wait")
	head := f.head(t)
	parents, _ := f.Parents(t.Context(), head)
	if code != 0 || err != nil || stderr != "" ||
		!reflect.DeepEqual(parents, []string{up}) || f.Remote["origin"].Refs["refs/heads/+topic"] != head || f.origin() != up ||
		!reflect.DeepEqual(f.pushed, [][]string{{head + ":refs/heads/+topic"}}) || len(f.leases) != 1 || f.leases[0] != nil {
		t.Errorf("exit %d, %v; parents %v; pushed %v; leases %v\n%s%s", code, err, parents, f.pushed, f.leases, stdout, stderr)
	}
}

func TestPushToRefusesUnderPRBeforeRouting(t *testing.T) {
	for _, branch := range []string{item, "main"} {
		f := prRepo(t)
		f.on(branch, mine)
		f.fetchErr = errors.New("must not fetch")
		code, stdout, stderr, err := call(t, f, "--json", "--to", "main")
		if r := reported(t, stdout); code != policy || err != nil || r.Outcome != "to-under-pr" || r.OK ||
			f.pushed != nil || f.ghCalls != nil || f.head(t) != mine || f.Named["refs/remotes/origin/main"] != "" {
			t.Errorf("on %s: exit %d, %v\n%s%s", branch, code, err, stdout, stderr)
		}
	}
}

func TestPRMainStillRefusesMismatchedUpstream(t *testing.T) {
	f := prRepo(t)
	f.on("main", mine)
	f.Tracking = map[string][2]string{"main": {"origin", "refs/heads/other"}}
	code, stdout, stderr, err := call(t, f, "--json")
	if r := reported(t, stdout); code != policy || err != nil || r.Outcome != "upstream-mismatch" || f.pushed != nil {
		t.Errorf("exit %d, %v\n%s%s", code, err, stdout, stderr)
	}
}
