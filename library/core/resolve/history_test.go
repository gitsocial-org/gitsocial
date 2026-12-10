// history_test.go - The number and the label of each row of a history against the rule of gitmsg.VersionLabel
package resolve_test

import (
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// TestHistoryLabels_equalTheOldRule checks that HistoryLabels gives each row the number and the label of gitmsg.VersionLabel, for each proposal mask of 1 to 6 rows and both values of the flag.
func TestHistoryLabels_equalTheOldRule(t *testing.T) {
	cases := 0
	for n := 1; n <= 6; n++ {
		for bits := 0; bits < 1<<n; bits++ {
			proposal := make([]bool, n)
			for i := range proposal {
				proposal[i] = bits&(1<<i) != 0
			}
			for _, firstIsOriginal := range []bool{true, false} {
				cases++
				got := resolve.HistoryLabels(proposal, firstIsOriginal)
				for i := range proposal {
					number, label := gitmsg.VersionLabel(i, proposal, i != n-1 || !firstIsOriginal)
					if got[i] != (resolve.HistoryLabel{Number: number, Label: label}) {
						t.Errorf("HistoryLabels(%v, %v)[%d] = %+v, want %d %s", proposal, firstIsOriginal, i, got[i], number, label)
					}
				}
			}
		}
	}
	if cases != 252 {
		t.Errorf("the test reads %d inputs, want 252", cases)
	}
}
