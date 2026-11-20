package storage

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"backup-server/model"
)

const (
	memberFileName = "member.json"

	// dummyKeyHash is compared against when an ID does not exist, so that
	// Authenticate takes about the same time for known and unknown IDs.
	dummyKeyHash = "0000000000000000000000000000000000000000000000000000000000000000"
)

// memberFile is the content of member.json.
type memberFile struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	KeyHash   string    `json:"key_hash"`
}

type memberRecord struct {
	member  model.Member
	keyHash string
}

// Members is the registry of members. It is safe for concurrent use.
type Members struct {
	mu       sync.RWMutex
	dataDir  string
	byID     map[string]memberRecord // member ID -> record
	idByName map[string]string       // lowercase name -> member ID
}

// NewMembers creates the registry and loads the members already on disk.
func NewMembers(dataDir string) (*Members, error) {
	root := MembersRoot(dataDir)
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, fmt.Errorf("creating members folder: %w", err)
	}

	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("reading members folder: %w", err)
	}

	m := &Members{
		dataDir:  dataDir,
		byID:     make(map[string]memberRecord),
		idByName: make(map[string]string),
	}

	for _, entry := range entries {
		id := entry.Name()
		if !entry.IsDir() || !model.ValidMemberID(id) {
			continue
		}

		dir, err := MemberDir(dataDir, id)
		if err != nil {
			return nil, fmt.Errorf("loading member %s: %w", id, err)
		}
		data, err := os.ReadFile(filepath.Join(dir, memberFileName))
		if errors.Is(err, fs.ErrNotExist) {
			slog.Warn("ignoring member folder without member.json", "member_id", id)
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("loading member %s: reading member file: %w", id, err)
		}

		rec, err := parseMemberFile(id, data)
		if err != nil {
			return nil, fmt.Errorf("loading member %s: %w", id, err)
		}

		lower := strings.ToLower(rec.member.Name)
		if otherID, taken := m.idByName[lower]; taken {
			return nil, fmt.Errorf("loading member %s: name already used by member %s", id, otherID)
		}
		m.byID[id] = rec
		m.idByName[lower] = id
	}
	return m, nil
}

// parseMemberFile decodes and checks a member.json found in the folder folderID.
func parseMemberFile(folderID string, data []byte) (memberRecord, error) {
	var f memberFile
	if err := json.Unmarshal(data, &f); err != nil {
		return memberRecord{}, fmt.Errorf("parsing member file: %w", err)
	}
	if f.ID != folderID {
		return memberRecord{}, errors.New("member file id does not match its folder")
	}
	if !model.ValidName(f.Name) {
		return memberRecord{}, errors.New("member file has an invalid name")
	}
	if !model.ValidHash(f.KeyHash) {
		return memberRecord{}, errors.New("member file has an invalid key hash")
	}
	return memberRecord{
		member: model.Member{
			ID:        f.ID,
			Name:      f.Name,
			CreatedAt: f.CreatedAt.UTC(),
		},
		keyHash: f.KeyHash,
	}, nil
}

// Add registers a member and returns it with its secret key, which is never
// stored. It returns model.ErrInvalidInput for an invalid name and
// model.ErrNameInUse when the name is taken, ignoring case.
func (m *Members) Add(ctx context.Context, name string) (member model.Member, memberKey string, err error) {
	if err := ctx.Err(); err != nil {
		return model.Member{}, "", err
	}
	if !model.ValidName(name) {
		return model.Member{}, "", fmt.Errorf("adding member: %w", model.ErrInvalidInput)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	lower := strings.ToLower(name)
	if _, taken := m.idByName[lower]; taken {
		return model.Member{}, "", fmt.Errorf("adding member: %w", model.ErrNameInUse)
	}

	var id string
	for {
		suffix, err := randomHex(8)
		if err != nil {
			return model.Member{}, "", fmt.Errorf("generating member id: %w", err)
		}
		id = "m_" + suffix
		if _, exists := m.byID[id]; !exists {
			break
		}
	}

	key, err := randomHex(16)
	if err != nil {
		return model.Member{}, "", fmt.Errorf("generating member key: %w", err)
	}
	keyHash := hashKey(key)

	member = model.Member{
		ID:        id,
		Name:      name,
		CreatedAt: time.Now().UTC().Truncate(time.Second),
	}

	if err := m.writeMember(member, keyHash); err != nil {
		return model.Member{}, "", err
	}

	m.byID[id] = memberRecord{member: member, keyHash: keyHash}
	m.idByName[lower] = id

	slog.Info("member added", "member_id", id)
	return member, key, nil
}

// writeMember creates the folder of a member and writes its member.json. When
// anything fails, the folder is removed so no half-made registration is left.
func (m *Members) writeMember(member model.Member, keyHash string) error {
	dir, err := MemberDir(m.dataDir, member.ID)
	if err != nil {
		return fmt.Errorf("locating member folder: %w", err)
	}
	if err := ensureDir(dir); err != nil {
		_ = os.RemoveAll(dir)
		return fmt.Errorf("creating member folder: %w", err)
	}

	data, err := json.MarshalIndent(memberFile{
		ID:        member.ID,
		Name:      member.Name,
		CreatedAt: member.CreatedAt,
		KeyHash:   keyHash,
	}, "", "  ")
	if err != nil {
		_ = os.RemoveAll(dir)
		return fmt.Errorf("encoding member file: %w", err)
	}

	if err := WriteFileAtomic(filepath.Join(dir, memberFileName), data, 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return fmt.Errorf("writing member file: %w", err)
	}
	return nil
}

// List returns all members in alphabetical order, ignoring case.
func (m *Members) List() []model.Member {
	m.mu.RLock()
	defer m.mu.RUnlock()

	list := make([]model.Member, 0, len(m.byID))
	for _, rec := range m.byID {
		list = append(list, rec.member)
	}
	sort.Slice(list, func(i, j int) bool {
		return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
	})
	return list
}

// Remove deletes a member and all the member's data. It returns
// model.ErrNotFound when no member has that name.
func (m *Members) Remove(ctx context.Context, name string) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	lower := strings.ToLower(name)
	id, ok := m.idByName[lower]
	if !ok {
		return fmt.Errorf("removing member: %w", model.ErrNotFound)
	}

	dir, err := MemberDir(m.dataDir, id)
	if err != nil {
		return fmt.Errorf("locating member folder: %w", err)
	}
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("removing member folder: %w", err)
	}

	delete(m.byID, id)
	delete(m.idByName, lower)

	slog.Info("member removed", "member_id", id)
	return nil
}

// Authenticate returns the member that owns the ID and key. Every failure
// returns model.ErrUnauthorized.
func (m *Members) Authenticate(memberID, memberKey string) (model.Member, error) {
	got := hashKey(memberKey)

	m.mu.RLock()
	rec, ok := m.byID[memberID]
	m.mu.RUnlock()

	if !ok {
		// Spend the same time as a real comparison; the result is ignored.
		subtle.ConstantTimeCompare([]byte(got), []byte(dummyKeyHash))
		return model.Member{}, model.ErrUnauthorized
	}
	if subtle.ConstantTimeCompare([]byte(got), []byte(rec.keyHash)) != 1 {
		return model.Member{}, model.ErrUnauthorized
	}
	return rec.member, nil
}

// hashKey returns the SHA-256 of the key text in lowercase hexadecimal.
func hashKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// randomHex returns n random bytes from crypto/rand as lowercase hexadecimal.
func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("reading random bytes: %w", err)
	}
	return hex.EncodeToString(b), nil
}
