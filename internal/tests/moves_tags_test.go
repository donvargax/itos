package tests

import (
	"reflect"
	"strings"
	"testing"
)

func TestIgnoredMoveTags(t *testing.T) {
	beforeText := "Feature: A\n\n  @ID-A-01\n  Scenario: Opens\n    When it runs\n"
	read := func(text string, ignored []string) *FeatureSet {
		t.Helper()
		set, err := readMoveFeatures(map[string]string{"a.feature": text}, movesOptions, ignored)
		if err != nil {
			t.Fatal(err)
		}
		return set
	}
	ignored := []string{"@smoke", "@wip", "@ID-A-01"}
	before := read(beforeText, ignored)
	for _, c := range []struct{ name, text, problem string }{
		{"standalone", strings.Replace(beforeText, "  @ID", "  @smoke\n  @ID", 1), ""},
		{"column-one ignored line", strings.Replace(beforeText, "  @ID", "@smoke\n  @ID", 1), ""},
		{"same line", strings.Replace(beforeText, "@ID-A-01", "@ID-A-01 @smoke", 1), ""},
		{"different token", strings.Replace(beforeText, "@ID-A-01", "@ID-A-01 @smoke-extra", 1), "changes the live scenario"},
		{"steps", strings.Replace(beforeText, "it runs", "it runs with @smoke", 1), "changes the live scenario"},
		{"doc string", beforeText + "      \"\"\"\n      @smoke\n      \"\"\"\n", "changes the live scenario"},
		{"WIP remains semantic", strings.Replace(beforeText, "@ID-A-01", "@wip\n  @ID-A-01", 1), "turns the live scenario"},
		{"ID remains semantic", strings.Replace(beforeText, "@ID-A-01", "@ID-A-02", 1), "brings the scenario"},
		{"feature tag kept", "@smoke\n" + beforeText, "changes the header"},
	} {
		t.Run(c.name, func(t *testing.T) {
			after := read(c.text, ignored)
			problems := MoveProblems(before, after, nil, Live{})
			if c.problem == "" {
				if len(problems) != 0 || len(MoveProblems(after, before, nil, Live{})) != 0 {
					t.Fatalf("adding/removing: %v", problems)
				}
			} else if len(problems) == 0 || !strings.Contains(problems[0], c.problem) {
				t.Fatalf("problems %v, want %s", problems, c.problem)
			}
		})
	}
	plain := read(beforeText, nil)
	if !reflect.DeepEqual(plain, before) {
		t.Fatalf("normalization changed the original: %+v / %+v", plain, before)
	}
	for _, text := range []string{"", "not Gherkin", "Feature: A\n  Scenario: No tags\n    When it runs\n"} {
		if got := withoutMoveTags(text, movesOptions, ignored); got != text {
			t.Fatalf("changed tagless or malformed text %q to %q", text, got)
		}
	}
	o := movesOptions
	o.ID = "["
	if _, err := readMoveFeatures(map[string]string{"a.feature": beforeText}, o, ignored); err == nil {
		t.Fatal("invalid ID pattern accepted")
	}
}
