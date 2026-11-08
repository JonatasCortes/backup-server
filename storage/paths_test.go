package storage

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"backup-server/model"
)

func TestMembersRoot(t *testing.T) {
	got := MembersRoot("data")
	want := filepath.Join("data", "members")
	if got != want {
		t.Errorf("MembersRoot(%q) = %q, want %q", "data", got, want)
	}
}

func TestMemberDirValid(t *testing.T) {
	got, err := MemberDir("data", "m_3f9a1c7e5b2d4a60")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := filepath.Join("data", "members", "m_3f9a1c7e5b2d4a60")
	if got != want {
		t.Errorf("MemberDir = %q, want %q", got, want)
	}
}

func TestMemberDirInvalid(t *testing.T) {
	tests := []struct {
		name string
		id   string
	}{
		{"empty", ""},
		{"parent traversal", "../../etc"},
		{"prefix with traversal", "m_../../../x"},
		{"absolute path", "/etc/passwd"},
		{"trailing slash", "m_3f9a1c7e5b2d4a60/"},
		{"uppercase", "m_3F9A1C7E5B2D4A60"},
		{"too short", "m_3f9a1c7e5b2d4a6"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := MemberDir("data", tt.id)
			if got != "" {
				t.Errorf("MemberDir(%q) = %q, want empty string", tt.id, got)
			}
			if !errors.Is(err, model.ErrInvalidInput) {
				t.Fatalf("MemberDir(%q) error = %v, want model.ErrInvalidInput", tt.id, err)
			}
			if tt.id != "" && strings.Contains(err.Error(), tt.id) {
				t.Errorf("error message %q leaks the received ID", err.Error())
			}
		})
	}
}

func TestNewTestMember(t *testing.T) {
	dataDir := t.TempDir()
	newTestMember(t, dataDir, testMemberA)

	dir, err := MemberDir(dataDir, testMemberA)
	if err != nil {
		t.Fatalf("MemberDir failed: %v", err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("member folder not created: %v", err)
	}
	if !info.IsDir() {
		t.Errorf("%q is not a folder", dir)
	}
}
