// version_test.go - Tests for the order of versions
package protocol

import "testing"

func TestLaterVersion(t *testing.T) {
	tests := []struct {
		name         string
		aTime, bTime int64
		aHash, bHash string
		want         bool
	}{
		{"later time", 200, 100, "aaa", "fff", true},
		{"earlier time", 100, 200, "fff", "aaa", false},
		{"same time, higher hash", 100, 100, "bbb", "aaa", true},
		{"same time, lower hash", 100, 100, "aaa", "bbb", false},
		{"same version", 100, 100, "aaa", "aaa", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := LaterVersion(tt.aTime, tt.aHash, tt.bTime, tt.bHash); got != tt.want {
				t.Errorf("LaterVersion(%d, %q, %d, %q) = %v, want %v", tt.aTime, tt.aHash, tt.bTime, tt.bHash, got, tt.want)
			}
		})
	}
}
