package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"backup-server/model"
)

const membersTestHash = "9b71d224bd62f3785d96d46ad3ea3d73319bfbc2890caadae2dff72519673ca7"

// membersTestNew creates a registry over a fresh temporary data folder.
func membersTestNew(t *testing.T) (*Members, string) {
	t.Helper()
	dir := t.TempDir()
	m, err := NewMembers(dir)
	if err != nil {
		t.Fatalf("NewMembers() error = %v", err)
	}
	return m, dir
}

// membersTestAdd registers a member and fails the test on error.
func membersTestAdd(t *testing.T, m *Members, name string) (model.Member, string) {
	t.Helper()
	member, key, err := m.Add(context.Background(), name)
	if err != nil {
		t.Fatalf("Add(%q) error = %v", name, err)
	}
	return member, key
}

// membersTestWriteFile writes content as members/<id>/member.json.
func membersTestWriteFile(t *testing.T, dataDir, id, content string) {
	t.Helper()
	dir := filepath.Join(MembersRoot(dataDir), id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "member.json"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// membersTestJSON builds the content of a member.json.
func membersTestJSON(id, name, keyHash string) string {
	return fmt.Sprintf(`{"id": %q, "name": %q, "created_at": "2026-10-16T14:00:00Z", "key_hash": %q}`,
		id, name, keyHash)
}

// membersTestFolders counts the member folders under dataDir.
func membersTestFolders(t *testing.T, dataDir string) int {
	t.Helper()
	entries, err := os.ReadDir(MembersRoot(dataDir))
	if err != nil {
		t.Fatal(err)
	}
	return len(entries)
}

func membersTestNames(list []model.Member) []string {
	names := make([]string, len(list))
	for i, mem := range list {
		names[i] = mem.Name
	}
	return names
}

func TestNewMembersEmpty(t *testing.T) {
	t.Run("missing data folder", func(t *testing.T) {
		dataDir := filepath.Join(t.TempDir(), "not-created-yet")
		m, err := NewMembers(dataDir)
		if err != nil {
			t.Fatalf("NewMembers() error = %v", err)
		}
		if info, err := os.Stat(MembersRoot(dataDir)); err != nil || !info.IsDir() {
			t.Errorf("members folder was not created: %v", err)
		}
		if got := m.List(); len(got) != 0 {
			t.Errorf("List() = %v, want empty", got)
		}
	})
	t.Run("empty data folder", func(t *testing.T) {
		m, _ := membersTestNew(t)
		if got := m.List(); len(got) != 0 {
			t.Errorf("List() = %v, want empty", got)
		}
	})
}

func TestNewMembersReload(t *testing.T) {
	first, dataDir := membersTestNew(t)
	member, key := membersTestAdd(t, first, "Ana")

	second, err := NewMembers(dataDir)
	if err != nil {
		t.Fatalf("NewMembers() error = %v", err)
	}
	list := second.List()
	if len(list) != 1 {
		t.Fatalf("List() has %d members, want 1", len(list))
	}
	if list[0].ID != member.ID || list[0].Name != "Ana" {
		t.Errorf("List()[0] = %+v, want %+v", list[0], member)
	}
	if !list[0].CreatedAt.Equal(member.CreatedAt) {
		t.Errorf("CreatedAt = %v, want %v", list[0].CreatedAt, member.CreatedAt)
	}
	if _, err := second.Authenticate(member.ID, key); err != nil {
		t.Errorf("Authenticate() after reload error = %v", err)
	}
}

func TestNewMembersIgnoredItems(t *testing.T) {
	_, dataDir := membersTestNew(t)
	root := MembersRoot(dataDir)

	// Incomplete registration: folder without member.json.
	if err := os.Mkdir(filepath.Join(root, testMemberB), 0o700); err != nil {
		t.Fatal(err)
	}
	// Loose file and folder that is not a member ID.
	if err := os.WriteFile(filepath.Join(root, "lixo.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "not-an-id"), 0o700); err != nil {
		t.Fatal(err)
	}

	m, err := NewMembers(dataDir)
	if err != nil {
		t.Fatalf("NewMembers() error = %v", err)
	}
	if got := m.List(); len(got) != 0 {
		t.Errorf("List() = %v, want empty", got)
	}
}

func TestNewMembersCorrupted(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{"broken json", `{"id": `},
		{"id differs from folder", membersTestJSON(testMemberB, "Ana", membersTestHash)},
		{"invalid name", membersTestJSON(testMemberA, "Ana Maria", membersTestHash)},
		{"invalid key hash", membersTestJSON(testMemberA, "Ana", "abc")},
		{"uppercase key hash", membersTestJSON(testMemberA, "Ana", strings.ToUpper(membersTestHash))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dataDir := t.TempDir()
			membersTestWriteFile(t, dataDir, testMemberA, tt.content)
			if _, err := NewMembers(dataDir); err == nil {
				t.Error("NewMembers() error = nil, want error")
			}
		})
	}

	t.Run("names differing only in case", func(t *testing.T) {
		dataDir := t.TempDir()
		membersTestWriteFile(t, dataDir, testMemberA, membersTestJSON(testMemberA, "Ana", membersTestHash))
		membersTestWriteFile(t, dataDir, testMemberB, membersTestJSON(testMemberB, "ana", membersTestHash))
		if _, err := NewMembers(dataDir); err == nil {
			t.Error("NewMembers() error = nil, want error")
		}
	})
}

func TestMembersAdd(t *testing.T) {
	m, _ := membersTestNew(t)
	member, key := membersTestAdd(t, m, "Ana")

	if !model.ValidMemberID(member.ID) {
		t.Errorf("ID %q is not valid", member.ID)
	}
	if member.Name != "Ana" {
		t.Errorf("Name = %q, want Ana", member.Name)
	}
	if member.CreatedAt.IsZero() {
		t.Error("CreatedAt is zero")
	}
	if member.CreatedAt.Location() != time.UTC {
		t.Errorf("CreatedAt location = %v, want UTC", member.CreatedAt.Location())
	}
	if member.CreatedAt.Nanosecond() != 0 {
		t.Errorf("CreatedAt has fractions of a second: %v", member.CreatedAt)
	}
	if !model.ValidMemberKey(key) {
		t.Errorf("key %q is not valid", key)
	}
}

func TestMembersAddFile(t *testing.T) {
	m, dataDir := membersTestNew(t)
	member, key := membersTestAdd(t, m, "Ana")

	dir, err := MemberDir(dataDir, member.ID)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "member.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading member.json: %v", err)
	}

	var f memberFile
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatalf("member.json is not valid JSON: %v", err)
	}
	sum := sha256.Sum256([]byte(key))
	if want := hex.EncodeToString(sum[:]); f.KeyHash != want {
		t.Errorf("key_hash = %q, want %q", f.KeyHash, want)
	}
	if f.ID != member.ID || f.Name != "Ana" {
		t.Errorf("member.json = %+v", f)
	}
	if strings.Contains(string(data), key) {
		t.Error("member.json contains the key")
	}

	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Errorf("file permission = %o, want 600", perm)
		}
		dirInfo, err := os.Stat(dir)
		if err != nil {
			t.Fatal(err)
		}
		if perm := dirInfo.Mode().Perm(); perm != 0o700 {
			t.Errorf("folder permission = %o, want 700", perm)
		}
	}
}

func TestMembersAddMany(t *testing.T) {
	m, _ := membersTestNew(t)
	ids := make(map[string]bool)
	keys := make(map[string]bool)
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		member, key := membersTestAdd(t, m, name)
		if ids[member.ID] {
			t.Errorf("repeated ID %q", member.ID)
		}
		if keys[key] {
			t.Errorf("repeated key %q", key)
		}
		ids[member.ID] = true
		keys[key] = true
	}
}

func TestMembersAddInvalidName(t *testing.T) {
	for _, name := range []string{"Ana Maria", "", "x!", "../x", strings.Repeat("a", 33)} {
		t.Run(fmt.Sprintf("%q", name), func(t *testing.T) {
			m, dataDir := membersTestNew(t)
			_, _, err := m.Add(context.Background(), name)
			if !errors.Is(err, model.ErrInvalidInput) {
				t.Errorf("Add() error = %v, want ErrInvalidInput", err)
			}
			if n := membersTestFolders(t, dataDir); n != 0 {
				t.Errorf("%d folders created, want 0", n)
			}
		})
	}
}

func TestMembersAddNameInUse(t *testing.T) {
	m, dataDir := membersTestNew(t)
	membersTestAdd(t, m, "Ana")

	_, _, err := m.Add(context.Background(), "ana")
	if !errors.Is(err, model.ErrNameInUse) {
		t.Errorf("Add() error = %v, want ErrNameInUse", err)
	}
	if n := membersTestFolders(t, dataDir); n != 1 {
		t.Errorf("%d member folders, want 1", n)
	}
}

func TestMembersAddCanceled(t *testing.T) {
	m, dataDir := membersTestNew(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, _, err := m.Add(ctx, "Ana")
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Add() error = %v, want context.Canceled", err)
	}
	if n := membersTestFolders(t, dataDir); n != 0 {
		t.Errorf("%d folders created, want 0", n)
	}
	if got := m.List(); len(got) != 0 {
		t.Errorf("List() = %v, want empty", got)
	}
}

func TestMembersAddWriteFailure(t *testing.T) {
	m, dataDir := membersTestNew(t)
	// Removing the parent folder makes ensureDir fail, because it never
	// creates parent folders.
	if err := os.RemoveAll(MembersRoot(dataDir)); err != nil {
		t.Fatal(err)
	}

	if _, _, err := m.Add(context.Background(), "Ana"); err == nil {
		t.Fatal("Add() error = nil, want error")
	}
	if got := m.List(); len(got) != 0 {
		t.Errorf("List() = %v, want empty after failed Add", got)
	}
}

func TestMembersList(t *testing.T) {
	t.Run("alphabetical order ignoring case", func(t *testing.T) {
		m, _ := membersTestNew(t)
		for _, name := range []string{"bia", "Ana", "Carlos"} {
			membersTestAdd(t, m, name)
		}
		got := membersTestNames(m.List())
		want := []string{"Ana", "bia", "Carlos"}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("List() names = %v, want %v", got, want)
		}
	})

	t.Run("empty is not nil", func(t *testing.T) {
		m, _ := membersTestNew(t)
		if got := m.List(); got == nil || len(got) != 0 {
			t.Errorf("List() = %#v, want empty non-nil slice", got)
		}
	})

	t.Run("returns a copy", func(t *testing.T) {
		m, _ := membersTestNew(t)
		membersTestAdd(t, m, "Ana")
		list := m.List()
		list[0].Name = "changed"
		if got := m.List()[0].Name; got != "Ana" {
			t.Errorf("Name = %q after changing the copy, want Ana", got)
		}
	})
}

func TestMembersRemove(t *testing.T) {
	t.Run("existing member with extra data", func(t *testing.T) {
		m, dataDir := membersTestNew(t)
		member, key := membersTestAdd(t, m, "Ana")
		dir, _ := MemberDir(dataDir, member.ID)
		if err := os.MkdirAll(filepath.Join(dir, "blobs", "9f"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "blobs", "9f", "x"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}

		if err := m.Remove(context.Background(), "Ana"); err != nil {
			t.Fatalf("Remove() error = %v", err)
		}
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("member folder still exists: %v", err)
		}
		if got := m.List(); len(got) != 0 {
			t.Errorf("List() = %v, want empty", got)
		}
		if _, err := m.Authenticate(member.ID, key); !errors.Is(err, model.ErrUnauthorized) {
			t.Errorf("Authenticate() error = %v, want ErrUnauthorized", err)
		}
	})

	t.Run("different spelling", func(t *testing.T) {
		m, _ := membersTestNew(t)
		membersTestAdd(t, m, "Ana")
		if err := m.Remove(context.Background(), "ANA"); err != nil {
			t.Errorf("Remove() error = %v", err)
		}
	})

	for _, name := range []string{"nobody", "../x"} {
		t.Run("not found "+name, func(t *testing.T) {
			m, _ := membersTestNew(t)
			if err := m.Remove(context.Background(), name); !errors.Is(err, model.ErrNotFound) {
				t.Errorf("Remove() error = %v, want ErrNotFound", err)
			}
		})
	}

	t.Run("add again after remove", func(t *testing.T) {
		m, _ := membersTestNew(t)
		first, _ := membersTestAdd(t, m, "Ana")
		if err := m.Remove(context.Background(), "Ana"); err != nil {
			t.Fatal(err)
		}
		second, _ := membersTestAdd(t, m, "Ana")
		if first.ID == second.ID {
			t.Error("new member reused the old ID")
		}
	})

	t.Run("new instance does not load removed member", func(t *testing.T) {
		m, dataDir := membersTestNew(t)
		membersTestAdd(t, m, "Ana")
		if err := m.Remove(context.Background(), "Ana"); err != nil {
			t.Fatal(err)
		}
		again, err := NewMembers(dataDir)
		if err != nil {
			t.Fatal(err)
		}
		if got := again.List(); len(got) != 0 {
			t.Errorf("List() = %v, want empty", got)
		}
	})

	t.Run("canceled context", func(t *testing.T) {
		m, _ := membersTestNew(t)
		membersTestAdd(t, m, "Ana")
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := m.Remove(ctx, "Ana"); !errors.Is(err, context.Canceled) {
			t.Errorf("Remove() error = %v, want context.Canceled", err)
		}
		if got := m.List(); len(got) != 1 {
			t.Errorf("List() has %d members, want 1", len(got))
		}
	})
}

func TestMembersAuthenticate(t *testing.T) {
	m, _ := membersTestNew(t)
	ana, anaKey := membersTestAdd(t, m, "Ana")
	bia, biaKey := membersTestAdd(t, m, "Bia")

	t.Run("correct credentials", func(t *testing.T) {
		got, err := m.Authenticate(ana.ID, anaKey)
		if err != nil {
			t.Fatalf("Authenticate() error = %v", err)
		}
		if got.ID != ana.ID || got.Name != "Ana" {
			t.Errorf("Authenticate() = %+v, want %+v", got, ana)
		}
	})

	failures := []struct {
		name string
		id   string
		key  string
	}{
		{"wrong key", ana.ID, strings.Repeat("a", 32)},
		{"unknown ID", testMemberB, anaKey},
		{"empty ID and key", "", ""},
		{"empty key", ana.ID, ""},
		{"malformed ID", "../../etc", anaKey},
		{"key of another member", ana.ID, biaKey},
		{"ID of another member", bia.ID, anaKey},
	}
	for _, tt := range failures {
		t.Run(tt.name, func(t *testing.T) {
			got, err := m.Authenticate(tt.id, tt.key)
			if err != model.ErrUnauthorized {
				t.Errorf("Authenticate() error = %v, want exactly ErrUnauthorized", err)
			}
			if got != (model.Member{}) {
				t.Errorf("Authenticate() member = %+v, want zero", got)
			}
		})
	}
}

func TestMembersConcurrent(t *testing.T) {
	m, _ := membersTestNew(t)
	const total = 20

	ana, anaKey := membersTestAdd(t, m, "base")

	stop := make(chan struct{})
	var readers sync.WaitGroup
	for i := 0; i < 4; i++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				m.List()
				if _, err := m.Authenticate(ana.ID, anaKey); err != nil {
					t.Errorf("Authenticate() error = %v", err)
					return
				}
				_, _ = m.Authenticate(ana.ID, "wrong")
			}
		}()
	}

	var writers sync.WaitGroup
	for i := 0; i < total; i++ {
		writers.Add(1)
		go func(i int) {
			defer writers.Done()
			name := fmt.Sprintf("member-%d", i)
			if _, _, err := m.Add(context.Background(), name); err != nil {
				t.Errorf("Add(%q) error = %v", name, err)
			}
		}(i)
	}
	writers.Wait()
	close(stop)
	readers.Wait()

	if got := len(m.List()); got != total+1 {
		t.Errorf("List() has %d members, want %d", got, total+1)
	}
}
