// history_test.go - The number and the label of each row of a history against the rule of the deleted gitmsg.VersionLabel
package resolve_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/gitsocial-org/gitsocial/library/core/resolve"
)

// oldVersionLabel is the body of the deleted gitmsg.VersionLabel, the table that HistoryLabels holds to.
func oldVersionLabel(index int, proposal []bool, hasEditOf bool) (int, string) {
	if proposal[index] {
		return 0, "proposal"
	}
	number := 0
	for _, other := range proposal[index:] {
		if !other {
			number++
		}
	}
	switch {
	case !slices.Contains(proposal[:index], false):
		return number, "current"
	case index == len(proposal)-1 && !hasEditOf:
		return number, "original"
	}
	return number, fmt.Sprintf("v%d", number)
}

// TestHistoryLabels_equalTheOldRule checks that HistoryLabels gives each row the number and the label of the deleted gitmsg.VersionLabel, for each proposal mask of 1 to 6 rows and both values of the flag.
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
					number, label := oldVersionLabel(i, proposal, i != n-1 || !firstIsOriginal)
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
