// ranges.go - Monthly date range utilities for unfollowed repo fetching
package social

import (
	"fmt"
	"time"

	"github.com/gitsocial-org/gitsocial/library/core/gitmsg"
)

// DateRange is a first and a last date, each as "2006-01-02": a month of a window fetch and a fetched range of a repository.
type DateRange struct {
	Start string
	End   string
}

// getMonthRange returns the first and last day of a given month.
func getMonthRange(year int, month time.Month) DateRange {
	first := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1)
	return DateRange{
		Start: first.Format("2006-01-02"),
		End:   last.Format("2006-01-02"),
	}
}

// InitialFetchMonths returns the month ranges of the first fetch of a repository that is not followed, from the UTC date of the value.
// Returns current month, plus previous month if today is before the 15th.
func InitialFetchMonths(ws gitmsg.Workspace) []DateRange {
	year, month, day := ws.Now.UTC().Date()
	var months []DateRange
	months = append(months, getMonthRange(year, month))
	if day < 15 {
		prevYear, prevMonth := year, month-1
		if prevMonth < 1 {
			prevMonth = 12
			prevYear--
		}
		months = append(months, getMonthRange(prevYear, prevMonth))
	}
	return months
}

// PreviousMonthRange returns the month range before the given YYYY-MM string.
func PreviousMonthRange(ws gitmsg.Workspace, yearMonth string) DateRange {
	t, err := time.Parse("2006-01", yearMonth)
	if err != nil {
		t = ws.Now.UTC()
	}
	prevYear, prevMonth := t.Year(), t.Month()-1
	if prevMonth < 1 {
		prevMonth = 12
		prevYear--
	}
	return getMonthRange(prevYear, prevMonth)
}

// NextMonthRange returns the month range after the given YYYY-MM string.
func NextMonthRange(ws gitmsg.Workspace, yearMonth string) DateRange {
	t, err := time.Parse("2006-01", yearMonth)
	if err != nil {
		t = ws.Now.UTC()
	}
	nextYear, nextMonth := t.Year(), t.Month()+1
	if nextMonth > 12 {
		nextMonth = 1
		nextYear++
	}
	return getMonthRange(nextYear, nextMonth)
}

// FormatMonthDisplay formats "2006-01" as "Jan 2006".
func FormatMonthDisplay(yearMonth string) string {
	t, err := time.Parse("2006-01", yearMonth)
	if err != nil {
		return yearMonth
	}
	return t.Format("Jan 2006")
}

// FormatMonthRangeDisplay formats a slice of months for display.
// Single month: "Jan 2026"
// Multiple months: "Nov 2025 – Jan 2026"
func FormatMonthRangeDisplay(months []string) string {
	if len(months) == 0 {
		return ""
	}
	if len(months) == 1 {
		return FormatMonthDisplay(months[0])
	}
	oldest := months[len(months)-1]
	newest := months[0]
	return fmt.Sprintf("%s – %s", FormatMonthDisplay(oldest), FormatMonthDisplay(newest))
}

// CurrentYearMonth returns the month of the UTC date of the value as "2006-01".
func CurrentYearMonth(ws gitmsg.Workspace) string {
	return ws.Now.UTC().Format("2006-01")
}

// YearMonthFromRange extracts the year-month string from a DateRange start date.
func YearMonthFromRange(r DateRange) string {
	return r.Start[:7]
}
