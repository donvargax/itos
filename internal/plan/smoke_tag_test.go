package plan

import (
	"strings"
	"testing"
)

func TestMakeTagSmoke(t *testing.T) {
	cfg := load(t, scratch)
	k := cfg.Tests.Values["scenario"]
	k.Smoke.Tag = text("@smoke")
	cfg.Tests.Values["scenario"] = k
	for _, c := range []struct {
		name string
		in   Input
		ids  []string
	}{
		{"ID-less smoke", Input{Known: true}, nil},
		{"snapshot and named IDs retained", Input{Known: true, Smoke: []string{"ID-A-01"}, Scenarios: []string{"ID-A-02"}}, []string{"ID-A-01", "ID-A-02"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, err := Make(cfg, c.in)
			if err != nil {
				t.Fatal(err)
			}
			run := strings.Join(p.Steps, "\n")
			if !strings.Contains(run, "@smoke") {
				t.Fatalf("no smoke tag in the planned run: %s", run)
			}
			for _, id := range c.ids {
				if !strings.Contains(run, id) {
					t.Errorf("no %s in the planned run: %s", id, run)
				}
			}
		})
	}
}
