package model

import (
	"strings"
	"testing"
)

func TestValidName(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  bool
	}{
		{"simple", "Ana", true},
		{"accent digit underscore hyphen", "José_2-b", true},
		{"32 ascii letters", strings.Repeat("a", 32), true},
		{"32 accented letters (64 bytes)", strings.Repeat("é", 32), true},
		{"empty", "", false},
		{"33 ascii letters", strings.Repeat("a", 33), false},
		{"space inside", "Ana Maria", false},
		{"exclamation mark", "Ana!", false},
		{"path traversal", "../x", false},
		{"digits of another alphabet", "١٢٣", false},
		{"invalid utf-8", "a\xffb", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ValidName(tt.input); got != tt.want {
				t.Errorf("ValidName(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

func TestValidMemberKey(t *testing.T) {
	tests := []struct {
		name string
		key  string
		want bool
	}{
		{"valid", "b3f1c2d4e5f60718293a4b5c6d7e8f90", true},
		{"32 letters a", strings.Repeat("a", 32), true},
		{"empty", "", false},
		{"31 characters", strings.Repeat("a", 31), false},
		{"33 characters", strings.Repeat("a", 33), false},
		{"uppercase", "B3F1C2D4E5F60718293A4B5C6D7E8F90", false},
		{"g outside a-f", strings.Repeat("a", 31) + "g", false},
		{"trailing space", strings.Repeat("a", 31) + " ", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ValidMemberKey(tt.key); got != tt.want {
				t.Errorf("ValidMemberKey(%q) = %v, want %v", tt.key, got, tt.want)
			}
		})
	}
}

func TestValidMemberID(t *testing.T) {
	tests := []struct {
		name string
		id   string
		want bool
	}{
		{"valid", "m_3f9a1c7e5b2d4a60", true},
		{"empty", "", false},
		{"no prefix", "3f9a1c7e5b2d4a60", false},
		{"only prefix", "m_", false},
		{"15 characters after prefix", "m_" + strings.Repeat("a", 15), false},
		{"17 characters after prefix", "m_" + strings.Repeat("a", 17), false},
		{"uppercase", "m_3F9A1C7E5B2D4A60", false},
		{"uppercase prefix", "M_3f9a1c7e5b2d4a60", false},
		{"letters outside a-f", "m_zzzzzzzzzzzzzzzz", false},
		{"path traversal", "../../etc", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ValidMemberID(tt.id); got != tt.want {
				t.Errorf("ValidMemberID(%q) = %v, want %v", tt.id, got, tt.want)
			}
		})
	}
}
