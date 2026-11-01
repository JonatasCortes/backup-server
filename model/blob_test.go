package model

import (
	"strings"
	"testing"
)

func TestValidHash(t *testing.T) {
	tests := []struct {
		name string
		hash string
		want bool
	}{
		{"all a", strings.Repeat("a", 64), true},
		{"real hash", "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08", true},
		{"empty", "", false},
		{"63 characters", strings.Repeat("a", 63), false},
		{"65 characters", strings.Repeat("a", 65), false},
		{"uppercase", strings.Repeat("A", 64), false},
		{"g in the middle", strings.Repeat("a", 30) + "g" + strings.Repeat("a", 33), false},
		{"trailing space", strings.Repeat("a", 63) + " ", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ValidHash(tt.hash); got != tt.want {
				t.Errorf("ValidHash(%q) = %v, want %v", tt.hash, got, tt.want)
			}
		})
	}
}
