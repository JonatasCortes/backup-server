package storage

import (
	"os"
	"testing"
)

// IDs of two members, for tests of every file of this package.
const (
	testMemberA = "m_3f9a1c7e5b2d4a60"
	testMemberB = "m_0a1b2c3d4e5f6071"
)

// newTestMember creates the folder of a member inside dataDir.
func newTestMember(t *testing.T, dataDir, memberID string) {
	t.Helper()
	dir, err := MemberDir(dataDir, memberID)
	if err != nil {
		t.Fatalf("MemberDir(%q) failed: %v", memberID, err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("creating member folder: %v", err)
	}
}
