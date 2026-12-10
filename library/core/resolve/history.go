// history.go - The number and the label of each row of the history of an item
package resolve

import "strconv"

// HistoryLabel is the number and the label of a row of a history; a proposal has the number 0.
type HistoryLabel struct {
	Number int    `json:"number"`
	Label  string `json:"label"`
}

// HistoryLabels returns the number and the label of each row of a history, from the latest row to the first.
func HistoryLabels(proposal []bool, firstIsOriginal bool) []HistoryLabel {
	number := 0
	for _, p := range proposal {
		if !p {
			number++
		}
	}
	out := make([]HistoryLabel, len(proposal))
	current := true
	for i, p := range proposal {
		if p {
			out[i] = HistoryLabel{Label: "proposal"}
			continue
		}
		label := "v" + strconv.Itoa(number)
		switch {
		case current:
			label = "current"
		case i == len(proposal)-1 && firstIsOriginal:
			label = "original"
		}
		out[i] = HistoryLabel{Number: number, Label: label}
		number--
		current = false
	}
	return out
}
