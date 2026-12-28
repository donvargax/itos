package idcounter

import (
	"strconv"
	"strings"
	"testing"

	"github.com/donvargax/itos/v8/internal/proptest"
	"pgregory.net/rapid"
)

// checksPerRemote is how many checks share a remote and its clones.
const checksPerRemote = 50

// The counter claimed on the remote holds under claims at once from clones of
// one repository, on real git: every claim answers what a sequential counter
// would, whichever of them lost a race and retried. A claim that lost sixteen
// is the only one allowed to fail, and it takes nothing.
func TestPropertyConcurrentRemoteCounterIsLinearizable(t *testing.T) {
	var stores []Store
	var remote string
	var series int
	proptest.Check(t, func(rt *rapid.T) {
		// Every check adds commits, objects and a counter file that later checks
		// pay for: on one remote the nightly's 1000 outgrow go test's limit.
		if series%checksPerRemote == 0 {
			stores, remote = clonedStores(t, 3)
		}
		series++
		category := "c" + strconv.Itoa(series)
		workers := rapid.IntRange(2, len(stores)).Draw(rt, "clones")
		history := run(category, stores[:workers], drawPlan(rt, workers))
		counter := strings.TrimSpace(gitAt(t, remote, "show", remoteRef+":counters/"+category))
		stored, err := strconv.Atoi(counter)
		if err != nil {
			rt.Fatalf("the remote's counter of %s reads %q", category, counter)
		}
		holds(rt, history, 0, stored, func(err error) bool { return strings.Contains(err.Error(), "kept advancing") })
	}, proptest.Checks(10))
}
