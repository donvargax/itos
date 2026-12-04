package features

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/cucumber/godog"
)

func initializeSmokeTag(sc *godog.ScenarioContext, w *world) {
	sc.Step(`^the scenario "([^"]*)" is staged with the column-one tag "([^"]*)"$`, w.stageColumnOneTag)
	sc.Step(`^the scenario "([^"]*)" is committed with the column-one tag "([^"]*)"$`, func(id, tag string) error {
		if err := w.stageColumnOneTag(id, tag); err != nil {
			return err
		}
		return w.commit("feat: add a column-one scenario tag")
	})
	sc.Step(`^the feature file "([^"]*)" has an ID-less scenario tagged "([^"]*)"$`, func(file, tags string) error {
		line := ""
		if tags != "" {
			line = "  " + tags + "\n"
		}
		return w.write(filepath.Join("features", file), "Feature: No ID\n"+line+"  Scenario: Runs without an ID\n    When it runs\n")
	})
	sc.Step(`^a smoke copy in "([^"]*)" with the tagged scenario "([^"]*)"$`, func(dir, id string) error {
		return w.write(filepath.Join(dir, "a.feature"), "Feature: Copy\n  "+id+" @smoke\n  Scenario: Copy runs\n    When it runs\n")
	})
	sc.Step(`^the file "([^"]*)" contains malformed Gherkin$`, func(path string) error {
		return w.write(path, "not a feature\n")
	})
	sc.Step(`^the smoke check reports (\d+) IDs$`, func(want int) error {
		var check struct {
			IDs int `json:"ids"`
		}
		if err := json.Unmarshal([]byte(w.stdout), &check); err != nil {
			return err
		}
		if check.IDs != want {
			return fmt.Errorf("smoke check reports %d IDs, want %d\n%s", check.IDs, want, w.report())
		}
		return nil
	})
	sc.Step(`^the smoke IDs are empty$`, func() error {
		var answer struct {
			IDs []string `json:"ids"`
		}
		if err := json.Unmarshal([]byte(w.stdout), &answer); err != nil {
			return err
		}
		if len(answer.IDs) != 0 {
			return fmt.Errorf("smoke IDs %v, want none\n%s", answer.IDs, w.report())
		}
		return nil
	})
	sc.Step(`^a feature file "([^"]*)" with the wip scenario "([^"]*)"$`, w.wipFeatureFile)
	sc.Step(`^the kind's smoke config is "([^"]*)"$`, func(mapping string) error {
		w.config.smokeConfig = mapping
		return w.writeConfig()
	})
	sc.Step(`^the smoke list file is missing$`, func() error {
		return os.Remove(filepath.Join(w.dir, "features/smoke.yaml"))
	})
	sc.Step(`^the kind "([^"]*)" has the wip tag "([^"]*)"$`, func(kind, tag string) error {
		if kind != w.testsKind() {
			return fmt.Errorf("the fixture has no kind %s", kind)
		}
		w.config.scenarioWipTag = tag
		return w.writeConfig()
	})
	sc.Step(`^the moves rule's ignored_tags is "([^"]*)"$`, func(tags string) error {
		w.config.moves.ignoredTags = strings.Split(tags, ", ")
		return w.writeConfig()
	})
	sc.Step(`^the scenario "([^"]*)" is staged with the tag "([^"]*)"$`, func(id, tag string) error {
		return w.stageScenarioEdit(id, fixtureTag(tag, true))
	})
	sc.Step(`^the scenario "([^"]*)" is staged without the tag "([^"]*)"$`, func(id, tag string) error {
		return w.stageScenarioEdit(id, fixtureTag(tag, false))
	})
	sc.Step(`^the scenario "([^"]*)" is committed with the tag "([^"]*)"$`, func(id, tag string) error {
		if err := w.stageScenarioEdit(id, fixtureTag(tag, true)); err != nil {
			return err
		}
		return w.commit("feat: add a scenario tag")
	})
	sc.Step(`^the scenario "([^"]*)" has the tag "([^"]*)" in the working tree only$`, func(id, tag string) error {
		_, err := w.editScenario(id, fixtureTag(tag, true))
		return err
	})
	sc.Step(`^the scenario "([^"]*)" loses the tag "([^"]*)" in the working tree only$`, func(id, tag string) error {
		_, err := w.editScenario(id, fixtureTag(tag, false))
		return err
	})
	sc.Step(`^the tag smoke config is committed without any feature files$`, func() error {
		files, err := filepath.Glob(filepath.Join(w.dir, "features", "*.feature"))
		if err != nil {
			return err
		}
		for _, file := range files {
			if err := os.Remove(file); err != nil {
				return err
			}
		}
		w.scenarioFiles = nil
		return w.commit("feat: configure the tag smoke set")
	})
	sc.Step(`^"([^"]*)" exits with code (\d+) after recording its arguments$`, func(script string, code int) error {
		text, err := os.ReadFile(filepath.Join(w.dir, script))
		if err != nil {
			return err
		}
		return w.writeScript(script, string(text)+fmt.Sprintf("exit %d\n", code))
	})
	sc.Step(`^itos plans CI over the commits after the first with data from HEAD$`, func() error {
		return w.itos("ci", "plan", w.commits[0], "HEAD", "--data-at", "HEAD", "--json")
	})
	sc.Step(`^the planned scenario selection includes "([^"]*)"$`, func(id string) error {
		return w.plannedSmokeID(id, true)
	})
	sc.Step(`^the planned scenario selection does not include "([^"]*)"$`, func(id string) error {
		return w.plannedSmokeID(id, false)
	})
}

func (w *world) stageColumnOneTag(id, tag string) error {
	return w.stageScenarioEdit(id, func(text, id string) string {
		return strings.Replace(fixtureTag(tag, true)(text, id), "  "+tag+"\n", tag+"\n", 1)
	})
}

// The reported layout puts the selection tag on its own line above the ID.
// Editing only that tag run also works when a fixture has several scenarios.
func fixtureTag(tag string, add bool) scenarioEdit {
	return func(text, id string) string {
		lines := strings.Split(text, "\n")
		for i, line := range lines {
			if !containsWord(line, id) || !strings.HasPrefix(strings.TrimSpace(line), "@") {
				continue
			}
			start := i
			for start > 0 && strings.HasPrefix(strings.TrimSpace(lines[start-1]), "@") {
				start--
			}
			if add {
				lines = append(lines[:start], append([]string{"  " + tag}, lines[start:]...)...)
				return strings.Join(lines, "\n")
			}
			for j := start; j <= i; j++ {
				if strings.TrimSpace(lines[j]) == tag {
					return strings.Join(append(lines[:j], lines[j+1:]...), "\n")
				}
			}
			return text
		}
		return text
	}
}

func containsWord(line, word string) bool {
	for _, field := range strings.Fields(line) {
		if field == word {
			return true
		}
	}
	return false
}

func (w *world) plannedSmokeID(id string, want bool) error {
	var plan struct {
		Steps []string `json:"steps"`
	}
	if err := json.Unmarshal([]byte(w.stdout), &plan); err != nil {
		return err
	}
	got := strings.Contains(strings.Join(plan.Steps, "\n"), id)
	if got != want {
		return fmt.Errorf("planned selection contains %s: %t, want %t\n%s", id, got, want, w.report())
	}
	return nil
}
