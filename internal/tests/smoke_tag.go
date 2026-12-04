package tests

import (
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	gherkin "github.com/cucumber/gherkin/go/v42"
	messages "github.com/cucumber/messages/go/v34"

	"github.com/donvargax/itos/v8/internal/config"
	"github.com/donvargax/itos/v8/internal/out"
)

// loadTagSmoke reads membership from the same tree as its caller's data.
// Gherkin's tag locations include standalone tag lines and inherited tags.
func loadTagSmoke(cfg *config.Loaded, name, at string, root *string) ([]SmokeFile, error) {
	k, err := KindOf(cfg, name)
	if err != nil {
		return nil, err
	}
	o, err := gherkinOptions(cfg, name, k)
	if err != nil {
		return nil, err
	}
	if root != nil {
		o.Root = *root
	}
	texts, err := featureTexts(cfg, at, o.Root)
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(texts))
	for path := range texts {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	files := []SmokeFile{}
	for _, path := range paths {
		rel, _ := filepath.Rel(o.Root, path)
		file, err := tagSmokeFile(texts[path], filepath.ToSlash(rel), *k.Smoke.Tag, o)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		files = append(files, file)
	}
	return files, nil
}

func tagSmokeFile(text, path, tag string, o Options) (SmokeFile, error) {
	file := SmokeFile{File: path}
	idTag, err := o.idTag()
	if err != nil {
		return file, err
	}
	var counter messages.Incrementing
	doc, err := gherkin.ParseGherkinDocument(strings.NewReader(text), counter.NewId)
	if err != nil || doc.Feature == nil {
		return file, err
	}
	walkScenarios(doc.Feature, func(inherited []*messages.Tag, _ []*messages.Step, s *messages.Scenario) {
		tags := slices.Concat(inherited, s.Tags)
		wip := slices.ContainsFunc(tags, func(t *messages.Tag) bool { return t.Name == o.WipTag })
		file.Live = file.Live || !wip
		if slices.ContainsFunc(tags, func(t *messages.Tag) bool { return t.Name == tag }) {
			id := scenarioID(idTag, s)
			if id != "" {
				id = o.TagPrefix + id
			}
			file.Scenarios = append(file.Scenarios, SmokeScenario{ID: id, Wip: wip})
		}
	})
	return file, nil
}

func tagSmokeIssues(k config.Kind, files []SmokeFile) []out.Problem {
	var found []out.Problem
	tag := *k.Smoke.Tag
	for _, file := range files {
		live := false
		for _, s := range file.Scenarios {
			if !s.Wip {
				live = true
				continue
			}
			name := s.ID
			if name == "" {
				name = "a scenario without an ID"
			}
			found = append(found, out.Problem{
				Rule:    "smoke-not-live",
				Message: fmt.Sprintf("%s in %s has smoke tag %s and WIP tag %s", name, file.File, tag, k.WipTag),
				Fix:     "remove " + tag + " from the WIP scenario",
			})
		}
		if k.Smoke.EveryFile && file.Live && !live {
			hint := "tag a live scenario with " + tag
			if k.Smoke.AddHint != nil {
				hint = *k.Smoke.AddHint
			}
			found = append(found, out.Problem{
				Rule:    "smoke-missing",
				Message: fmt.Sprintf("%s has no live smoke scenario tagged %s", file.File, tag),
				Fix:     hint,
			})
		}
	}
	return found
}
