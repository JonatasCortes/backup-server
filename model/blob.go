package model

// ValidHash reports whether hash is a SHA-256 written as 64 lowercase hex characters.
func ValidHash(hash string) bool {
	return len(hash) == 64 && isLowerHex(hash)
}

// isLowerHex reports whether s is not empty and has only the characters 0-9 and a-f.
func isLowerHex(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9') && !(c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
