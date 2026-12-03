// component_nav_panel_test.go - The navigation panel scrolls to its cursor
package tuicore

import "testing"

// TestNavScrollOffset_smallestOffsetThatShowsTheCursor: all lines that fit, or a cursor in the first window, give 0; else the cursor is the last line shown.
func TestNavScrollOffset_smallestOffsetThatShowsTheCursor(t *testing.T) {
	for _, tc := range []struct{ cursor, count, height, want int }{
		{23, 20, 20, 0},
		{-1, 30, 20, 0},
		{0, 30, 20, 0},
		{19, 30, 20, 0},
		{20, 30, 20, 1},
		{29, 30, 20, 10},
		{40, 30, 20, 10},
	} {
		if got := navScrollOffset(tc.cursor, tc.count, tc.height); got != tc.want {
			t.Errorf("navScrollOffset(%d, %d, %d) = %d, want %d", tc.cursor, tc.count, tc.height, got, tc.want)
		}
	}
}
