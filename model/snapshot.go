package model

import (
	"strconv"
	"strings"
	"time"
)

const snapshotIDPrefix = "snap_"

// FileEntry describes one file inside a snapshot.
type FileEntry struct {
	Path    string    `json:"path"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"mod_time"`
	Hash    string    `json:"hash"`
}

// Snapshot is the record of how a folder was at one moment.
type Snapshot struct {
	ID         string      `json:"snapshot_id"`
	FolderName string      `json:"folder_name"`
	Label      string      `json:"label"`
	CreatedAt  time.Time   `json:"created_at"`
	Files      []FileEntry `json:"files"`
}

// SnapshotSummary is a Snapshot without its file list, used when listing.
type SnapshotSummary struct {
	ID         string    `json:"snapshot_id"`
	FolderName string    `json:"folder_name"`
	Label      string    `json:"label"`
	CreatedAt  time.Time `json:"created_at"`
	FileCount  int       `json:"file_count"`
	TotalSize  int64     `json:"total_size"`
}

// FormatSnapshotID returns the ID of the n-th snapshot, such as "snap_3".
func FormatSnapshotID(n int64) string {
	return snapshotIDPrefix + strconv.FormatInt(n, 10)
}

// ParseSnapshotID returns the number inside a snapshot ID. The boolean is false
// when id is not "snap_" followed by a positive integer without leading zeros.
func ParseSnapshotID(id string) (int64, bool) {
	if !strings.HasPrefix(id, snapshotIDPrefix) {
		return 0, false
	}
	digits := id[len(snapshotIDPrefix):]
	// Check the characters first: strconv.ParseInt would accept "+5" and "-5".
	if digits == "" || digits[0] == '0' {
		return 0, false
	}
	for i := 0; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || n <= 0 {
		return 0, false // does not fit in an int64
	}
	return n, true
}

// ValidSnapshotID reports whether id has the format returned by FormatSnapshotID.
func ValidSnapshotID(id string) bool {
	_, ok := ParseSnapshotID(id)
	return ok
}
