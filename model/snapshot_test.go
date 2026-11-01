package model

import (
	"encoding/json"
	"testing"
	"time"
)

func TestFormatSnapshotID(t *testing.T) {
	tests := []struct {
		n    int64
		want string
	}{
		{1, "snap_1"},
		{12, "snap_12"},
	}
	for _, tt := range tests {
		if got := FormatSnapshotID(tt.n); got != tt.want {
			t.Errorf("FormatSnapshotID(%d) = %q, want %q", tt.n, got, tt.want)
		}
	}
}

func TestParseSnapshotID(t *testing.T) {
	tests := []struct {
		name   string
		id     string
		wantN  int64
		wantOK bool
	}{
		{"one", "snap_1", 1, true},
		{"twelve", "snap_12", 12, true},
		{"max int64", "snap_9223372036854775807", 9223372036854775807, true},
		{"empty", "", 0, false},
		{"no number", "snap_", 0, false},
		{"zero", "snap_0", 0, false},
		{"leading zero", "snap_03", 0, false},
		{"minus sign", "snap_-1", 0, false},
		{"plus sign", "snap_+1", 0, false},
		{"trailing letter", "snap_1a", 0, false},
		{"uppercase prefix", "SNAP_1", 0, false},
		{"space after prefix", "snap_ 1", 0, false},
		{"overflow", "snap_9223372036854775808", 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n, ok := ParseSnapshotID(tt.id)
			if n != tt.wantN || ok != tt.wantOK {
				t.Errorf("ParseSnapshotID(%q) = (%d, %v), want (%d, %v)", tt.id, n, ok, tt.wantN, tt.wantOK)
			}
			if got := ValidSnapshotID(tt.id); got != tt.wantOK {
				t.Errorf("ValidSnapshotID(%q) = %v, want %v", tt.id, got, tt.wantOK)
			}
		})
	}
}

func TestSnapshotIDRoundTrip(t *testing.T) {
	for _, n := range []int64{1, 9, 10, 12345} {
		got, ok := ParseSnapshotID(FormatSnapshotID(n))
		if !ok || got != n {
			t.Errorf("ParseSnapshotID(FormatSnapshotID(%d)) = (%d, %v), want (%d, true)", n, got, ok, n)
		}
	}
}

func TestSnapshotJSONNames(t *testing.T) {
	when := time.Date(2026, 10, 15, 11, 35, 0, 0, time.UTC)
	entry := FileEntry{Path: "a.txt", Size: 4, ModTime: when, Hash: "h"}
	tests := []struct {
		name  string
		value any
		keys  []string
	}{
		{"FileEntry", entry, []string{"path", "size", "mod_time", "hash"}},
		{
			"Snapshot",
			Snapshot{ID: "snap_1", FolderName: "f", Label: "l", CreatedAt: when, Files: []FileEntry{entry}},
			[]string{"snapshot_id", "folder_name", "label", "created_at", "files"},
		},
		{
			"SnapshotSummary",
			SnapshotSummary{ID: "snap_1", FolderName: "f", Label: "l", CreatedAt: when, FileCount: 1, TotalSize: 4},
			[]string{"snapshot_id", "folder_name", "label", "created_at", "file_count", "total_size"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := json.Marshal(tt.value)
			if err != nil {
				t.Fatalf("json.Marshal: %v", err)
			}
			var got map[string]any
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatalf("json.Unmarshal: %v", err)
			}
			if len(got) != len(tt.keys) {
				t.Errorf("JSON has %d fields, want %d: %s", len(got), len(tt.keys), data)
			}
			for _, k := range tt.keys {
				if _, ok := got[k]; !ok {
					t.Errorf("JSON is missing field %q: %s", k, data)
				}
			}
		})
	}
}
