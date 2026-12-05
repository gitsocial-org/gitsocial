// fetch_test.go - Tests for the release commit processors
package release

import "testing"

func TestProcessors(t *testing.T) {
	procs := Processors()
	if len(procs) != 1 {
		t.Errorf("len(Processors()) = %d, want 1", len(procs))
	}
}
