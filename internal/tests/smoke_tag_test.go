package tests

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/donvargax/itos/v8/internal/store/tree/port/porttest"
)

func TestTagSmokeFile(t *testing.T) {
	for _, c := range []struct {
		name, text string
		live       bool
		selected   []SmokeScenario
	}{
		{"standalone and same-line tags", "Feature: A\n  @smoke\n  @ID-A-01\n  Scenario: One\n    When it runs\n  @ID-A-02 @smoke\n  Scenario: Two\n    When it runs\n", true,
			[]SmokeScenario{{ID: "@ID-A-01"}, {ID: "@ID-A-02"}}},
		{"exact tokens", "Feature: A\n  @ID-A-01 @smoke-extra\n  Scenario: One\n    When it runs\n", true, nil},
		{"inherited WIP", "@wip\nFeature: A\n  @ID-A-01 @smoke\n  Scenario: One\n    When it runs\n", false,
			[]SmokeScenario{{ID: "@ID-A-01", Wip: true}}},
		{"standalone WIP", "Feature: A\n  @wip\n  @smoke\n  @ID-A-01\n  Scenario: One\n    When it runs\n", false,
			[]SmokeScenario{{ID: "@ID-A-01", Wip: true}}},
		{"no ID", "Feature: A\n  @smoke\n  Scenario: Unnamed\n    When it runs\n", true, []SmokeScenario{{}}},
		{"no ID and WIP", "Feature: A\n  @wip @smoke\n  Scenario: Unnamed\n    When it runs\n", false, []SmokeScenario{{Wip: true}}},
		{"no ID and no smoke", "Feature: A\n  Scenario: Unnamed\n    When it runs\n", true, nil},
		{"empty", "", false, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			file, err := tagSmokeFile(c.text, "a.feature", "@smoke", movesOptions)
			if err != nil || file.Live != c.live || !reflect.DeepEqual(file.Scenarios, c.selected) {
				t.Fatalf("tagSmokeFile: %+v, %v; want live %t, scenarios %+v", file, err, c.live, c.selected)
			}
		})
	}
	if _, err := tagSmokeFile("not a feature", "a.feature", "@smoke", movesOptions); err == nil {
		t.Fatal("malformed Gherkin was accepted")
	}
	o := movesOptions
	o.ID = "["
	if _, err := tagSmokeFile("", "a.feature", "@smoke", o); err == nil {
		t.Fatal("invalid ID pattern was accepted")
	}
}

func TestLoadTagSmokeTrees(t *testing.T) {
	cfg := load(t, `version: 1
tests:
  scenario: { root: features, id: "ID-[A-Z]+-\\d+", tag_prefix: "@", smoke: { tag: "@smoke", every_file: true } }
`)
	text := "Feature: A\n  @ID-A-01 @smoke\n  Scenario: One\n    When it runs\n"
	cfg.Trees = porttest.Trees{Common: ".git", Files: map[string]map[string]string{
		"abc":   {"features/a.feature": text, "other/b.feature": strings.ReplaceAll(text, "ID-A-01", "ID-B-01")},
		"index": {"features/c.feature": strings.ReplaceAll(text, "ID-A-01", "ID-C-01"), "other/d.feature": strings.ReplaceAll(text, "ID-A-01", "ID-D-01")},
		"bad":   {"features/a.feature": "not a feature\n"},
	}}
	cfg.Source, _ = cfg.Trees.At(context.Background(), "index")
	k, _ := KindOf(cfg, "scenario")
	for _, c := range []struct{ at, want string }{{"abc", "ID-A-01"}, {"", "ID-C-01"}} {
		files, err := LoadSmokeAt(cfg, "scenario", c.at)
		if err != nil || !reflect.DeepEqual(SmokeIDs(k, files), []string{c.want}) {
			t.Fatalf("at %q: %+v, %v", c.at, files, err)
		}
	}
	root := "other"
	files, err := loadTagSmoke(cfg, "scenario", "abc", &root)
	if err != nil || !reflect.DeepEqual(SmokeIDs(k, files), []string{"ID-B-01"}) {
		t.Fatalf("root override: %+v, %v", files, err)
	}
	files, err = LoadSmokeUnder(cfg, "scenario", &root)
	if err != nil || !reflect.DeepEqual(SmokeIDs(k, files), []string{"ID-D-01"}) {
		t.Fatalf("source's root override: %+v, %v", files, err)
	}
	if _, err := LoadSmokeAt(cfg, "scenario", "bad"); err == nil || !strings.Contains(err.Error(), "features/a.feature") {
		t.Fatalf("malformed selected feature: %v", err)
	}
	if _, err := loadTagSmoke(cfg, "missing", "abc", nil); err == nil {
		t.Fatal("missing kind was accepted")
	}
	broken := cfg.Tests.Values["scenario"]
	broken.Root = nil
	cfg.Tests.Values["scenario"] = broken
	if _, err := loadTagSmoke(cfg, "scenario", "abc", nil); err == nil {
		t.Fatal("missing root was accepted")
	}
}

func TestLoadTagSmokeReadError(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.Mkdir("features", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "missing"), filepath.Join("features", "a.feature")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	cfg := load(t, `version: 1
tests:
  scenario: { root: features, id: "ID-[A-Z]+-\\d+", smoke: { tag: "@smoke" } }
`)
	if _, err := LoadSmoke(cfg, "scenario"); err == nil || !os.IsNotExist(err) {
		t.Fatalf("unreadable feature: %v", err)
	}
}

func TestTagSmokeIssuesAndIDs(t *testing.T) {
	cfg := load(t, `version: 1
tests:
  scenario: { root: features, id: "ID-[A-Z]+-\\d+", tag_prefix: "@", smoke: { tag: "@smoke", every_file: true, add_hint: "choose one" } }
`)
	k, _ := KindOf(cfg, "scenario")
	files := []SmokeFile{{File: "a.feature", Live: true, Scenarios: []SmokeScenario{{ID: "@ID-A-01", Wip: true}}}}
	issues := tagSmokeIssues(k, files)
	if len(issues) != 2 || issues[0].Rule != "smoke-not-live" || issues[1].Fix != "choose one" {
		t.Fatalf("issues: %+v", issues)
	}
	if ids := SmokeIDs(k, files); len(ids) != 0 {
		t.Fatalf("WIP smoke IDs: %v", ids)
	}
	unnamed := []SmokeFile{{Scenarios: []SmokeScenario{{}}}}
	if ids := SmokeIDs(k, unnamed); len(ids) != 0 {
		t.Fatalf("ID-less tag selection adds IDs: %v", ids)
	}
	fileKind := k
	fileKind.Smoke.Tag = nil
	if ids := SmokeIDs(fileKind, unnamed); !reflect.DeepEqual(ids, []string{""}) {
		t.Fatalf("file-form IDs changed: %#v", ids)
	}
	k.Smoke.EveryFile = false
	if issues := tagSmokeIssues(k, files); len(issues) != 1 {
		t.Fatalf("every_file false: %+v", issues)
	}
}

func TestRecognizeTagSmoke(t *testing.T) {
	cfg := load(t, `version: 1
tests:
  scenario:
    smoke: { tag: "@smoke" }
    recognize: [{ command: "smoke-run", as: smoke }]
`)
	selection, ok, err := Recognize(cfg, "scenario", "smoke-run", nil)
	if err != nil || !ok || selection.Kind != SelectPattern || selection.Pattern != "@smoke" {
		t.Fatalf("recognized smoke selection: %+v, %t, %v", selection, ok, err)
	}
}
