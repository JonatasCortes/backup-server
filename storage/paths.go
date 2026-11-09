package storage

import (
	"fmt"
	"path/filepath"

	"backup-server/model"
)

// MembersRoot returns the folder that holds the folders of all members.
func MembersRoot(dataDir string) string {
	return filepath.Join(dataDir, "members")
}

// MemberDir returns the folder of one member. It returns model.ErrInvalidInput
// when memberID is not a valid member ID, so a crafted ID can never point
// outside the data folder.
func MemberDir(dataDir, memberID string) (string, error) {
	if !model.ValidMemberID(memberID) {
		return "", fmt.Errorf("member folder: %w", model.ErrInvalidInput)
	}
	return filepath.Join(MembersRoot(dataDir), memberID), nil
}
