package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"github.com/donvargax/itos/v8/internal/git"
)

// TestMain drops the variables a git hook exports, and exports the real git
// as ITOS_GIT, so the git the notes run reads the scratch repository (as
// tools/bin/release-version's tests do).
func TestMain(m *testing.M) {
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY", "GIT_PREFIX", "GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS"} {
		os.Unsetenv(name)
	}
	git.Export(runtime.GOOS)
	os.Exit(m.Run())
}

// upgrading.json holds what the Upgrading section quotes, in its order, with
// previous the range's start as X.Y.Z and every list empty rather than null.
func TestAsset(t *testing.T) {
	n := notes{
		Version: "3.1.0",
		From:    "v3.0.0",
		Commits: []commit{
			{SHA: "a1", Header: "feat!: drop work.adr", Breaking: "feat!: drop work.adr"},
			{SHA: "b2", Header: "fix: a bug"},
			{SHA: "c3", Header: "feat: a thing", Breaking: "Set work.decisions.\nThen delete docs/adr."},
		},
		Upgrading: []footer{{SHA: "c3", Subject: "feat: a thing", Text: "Move the records."}},
		Changes:   []footer{{SHA: "b2", Subject: "fix: a bug", Text: "ask.yaml: ask record writes"}},
		Config:    []finding{{Path: "work.adr", Change: "key removed", Breaking: true}},
	}
	got, err := json.Marshal(n.asset())
	if err != nil {
		t.Fatal(err)
	}
	want := `{"schema":1,"version":"3.1.0","previous":"3.0.0",` +
		`"breaking":[{"commit":"a1","header":"feat!: drop work.adr","text":"feat!: drop work.adr"},` +
		`{"commit":"c3","header":"feat: a thing","text":"Set work.decisions.\nThen delete docs/adr."}],` +
		`"upgrading":[{"commit":"c3","header":"feat: a thing","text":"Move the records."}],` +
		`"changes":[{"commit":"b2","header":"fix: a bug","text":"ask.yaml: ask record writes"}],` +
		`"config":[{"key":"work.adr","change":"key removed"}]}`
	if string(got) != want {
		t.Errorf("asset:\n got %s\nwant %s", got, want)
	}

	empty, err := json.Marshal(notes{Version: "0.1.0"}.asset())
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"schema":1,"version":"0.1.0","previous":"","breaking":[],"upgrading":[],"changes":[],"config":[]}`; string(empty) != want {
		t.Errorf("a first release's asset:\n got %s\nwant %s", empty, want)
	}
}

// A release candidate's notes say it is a pre-release, of which release, and
// how to pin it; a release's say nothing of the kind. The version taken is
// X.Y.Z or a candidate of it, X.Y.Z-rc.N (T-118).
func TestPrereleaseNotes(t *testing.T) {
	for _, v := range []string{"7.0.0", "7.0.0-rc.1", "7.0.0-rc.12"} {
		if !semver.MatchString(v) {
			t.Errorf("-version %s is refused", v)
		}
	}
	for _, v := range []string{"7.0.0-beta.1", "7.0.0-rc", "7.0.0-rc.1+b", "v7.0.0"} {
		if semver.MatchString(v) {
			t.Errorf("-version %s is taken", v)
		}
	}
	hashes := map[string]string{}
	for _, p := range platforms {
		hashes[p] = "00"
	}
	rc := notes{Version: "8.0.0-rc.2", Candidate: "8.0.0", From: "v7.5.0", Hashes: hashes, Module: modulePath("8.0.0-rc.2")}
	text, err := rc.render()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# itos 8.0.0-rc.2\n", "**A pre-release**, a candidate for 8.0.0",
		"`tools/bin/release-version/prerelease` says `rc`",
		"never as latest", "`itos pin 8.0.0-rc.2` pins this one", "run from v7.5.0, the last\nstable release",
		"go install github.com/donvargax/itos/v8/cmd/itos@v8.0.0-rc.2"} {
		if !strings.Contains(text, want) {
			t.Errorf("an rc's notes lack %q:\n%s", want, text)
		}
	}
	final := notes{Version: "8.0.0", From: "v7.5.0", Hashes: hashes, Module: modulePath("8.0.0")}
	text, err = final.render()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "pre-release") {
		t.Errorf("a release's notes say pre-release:\n%s", text)
	}
}

// A release's notes name each Go and module version go.mod changed since the
// last one, so a release with no feat and no fix still says what it brings.
func TestGoModNotes(t *testing.T) {
	t.Chdir(t.TempDir())
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command(git.Bin(runtime.GOOS), args...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@localhost",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@localhost", "GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	release := func(tag, mod string) {
		t.Helper()
		if err := os.WriteFile("go.mod", []byte(mod), 0o644); err != nil {
			t.Fatal(err)
		}
		run("add", "go.mod")
		run("commit", "-q", "-m", "build: "+tag)
		run("tag", tag)
	}
	run("init", "-q")
	release("v1.0.0", "module m\n\ngo 1.27\n\ntoolchain go1.27.3\n\nrequire (\n\ta.example/kept v1.0.0\n\ta.example/gone v1.0.0\n\ta.example/up v1.0.0\n)\n")
	release("v1.0.1", "module m\n\ngo 1.28\n\ntoolchain go1.27.5\n\nrequire (\n\ta.example/kept v1.0.0\n\ta.example/new v0.1.0 // indirect\n\ta.example/up v1.2.0\n)\n")

	changes, err := goModChanges("v1.0.0", "v1.0.1")
	if err != nil {
		t.Fatal(err)
	}
	n := notes{Version: "1.0.1", From: "v1.0.0", GoMod: changes,
		Commits: []commit{{SHA: "a1b2c3d4", Header: "build: v1.0.1", Type: "build"}}}
	n.Hashes = map[string]string{}
	text, err := n.render()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"a fix, or a `build` of `go.mod` or `go.sum`, a patch",
		"## Go and modules\n",
		"- Go toolchain: go1.27.3 → go1.27.5\n",
		"- `go` directive: 1.27 → 1.28\n",
		"- `a.example/gone`: v1.0.0 → removed\n",
		"- `a.example/new` (indirect): added v0.1.0\n",
		"- `a.example/up`: v1.0.0 → v1.2.0\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the notes lack %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "a.example/kept") {
		t.Errorf("the notes name an unchanged module:\n%s", text)
	}

	same, err := goModChanges("v1.0.1", "v1.0.1")
	if err != nil {
		t.Fatal(err)
	}
	n.GoMod = same
	if text, err = n.render(); err != nil || strings.Contains(text, "## Go and modules") {
		t.Errorf("with go.mod unchanged the notes still have the section (%v):\n%s", err, text)
	}
}
