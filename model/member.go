package model

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	memberIDPrefix = "m_"
	memberIDHexLen = 16
	memberKeyLen   = 32
	maxNameChars   = 32
)

// Member is a person registered by the host. It never holds the member's key.
type Member struct {
	ID        string // "m_" followed by 16 lowercase hex characters
	Name      string
	CreatedAt time.Time
}

// ValidName reports whether name has 1 to 32 characters, each one a letter,
// an ASCII digit, "_" or "-".
func ValidName(name string) bool {
	n := utf8.RuneCountInString(name)
	if n < 1 || n > maxNameChars {
		return false
	}
	for _, r := range name {
		switch {
		case r >= '0' && r <= '9':
		case r == '_' || r == '-':
		case unicode.IsLetter(r):
		default:
			// Includes utf8.RuneError, so invalid UTF-8 is rejected too.
			return false
		}
	}
	return true
}

// ValidMemberID reports whether id is "m_" followed by 16 lowercase hex characters.
func ValidMemberID(id string) bool {
	if !strings.HasPrefix(id, memberIDPrefix) {
		return false
	}
	rest := id[len(memberIDPrefix):]
	return len(rest) == memberIDHexLen && isLowerHex(rest)
}

// ValidMemberKey reports whether key is 32 lowercase hex characters.
func ValidMemberKey(key string) bool {
	return len(key) == memberKeyLen && isLowerHex(key)
}
