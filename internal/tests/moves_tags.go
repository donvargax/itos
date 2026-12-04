package tests

import (
	"slices"
	"strings"

	gherkin "github.com/cucumber/gherkin/go/v42"
	messages "github.com/cucumber/messages/go/v34"
)

// Only the moves reader drops ignored tags. Listings, fingerprints and smoke
// membership still see them. Canonical tag lines keep a standalone tag from
// becoming part of the preceding scenario or the feature's header.
func readMoveFeatures(texts map[string]string, o Options, ignored []string) (*FeatureSet, error) {
	if len(ignored) == 0 {
		return ReadFeatures(texts, o)
	}
	normalized := make(map[string]string, len(texts))
	for path, text := range texts {
		normalized[path] = withoutMoveTags(text, o, ignored)
	}
	return ReadFeatures(normalized, o)
}

func withoutMoveTags(text string, o Options, ignored []string) string {
	idTag, err := o.idTag()
	if err != nil {
		return text // ReadFeatures reports an invalid ID pattern.
	}
	var counter messages.Incrementing
	doc, err := gherkin.ParseGherkinDocument(strings.NewReader(text), counter.NewId)
	if err != nil || doc.Feature == nil {
		return text
	}
	lines := strings.Split(text, "\n")
	replaced := map[int]string{}
	dropped := map[int]bool{}
	walkScenarios(doc.Feature, func(_ []*messages.Tag, _ []*messages.Step, s *messages.Scenario) {
		if len(s.Tags) == 0 {
			return
		}
		var kept []string
		first := -1
		for _, tag := range s.Tags {
			line := int(tag.Location.Line) - 1
			dropped[line] = true
			// ID and WIP tags still decide identity and liveness even if listed.
			if tag.Name == o.WipTag || idTag.MatchString(tag.Name) || !slices.Contains(ignored, tag.Name) {
				if first < 0 {
					first = line
				}
				kept = append(kept, tag.Name)
			}
		}
		if len(kept) > 0 {
			indent := lines[first][:len(lines[first])-len(strings.TrimLeft(lines[first], " \t"))]
			replaced[first] = indent + strings.Join(kept, " ")
		}
	})
	var kept []string
	for i, line := range lines {
		if replacement, ok := replaced[i]; ok {
			kept = append(kept, replacement)
		} else if !dropped[i] {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}
