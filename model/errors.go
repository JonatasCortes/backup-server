// Package model holds the data types of the system and the rules that say
// whether a value is valid. It does not touch the disk or the network.
package model

import "errors"

// Business errors shared by every package. Compare them with errors.Is.
var (
	// ErrNotFound means the requested resource does not exist.
	ErrNotFound = errors.New("not found")

	// ErrUnauthorized means the member ID or key is missing or wrong.
	ErrUnauthorized = errors.New("unauthorized")

	// ErrInvalidInput means a value broke the rules of its field.
	ErrInvalidInput = errors.New("invalid input")

	// ErrNameInUse means another member already has the same name.
	ErrNameInUse = errors.New("member name already in use")

	// ErrInvalidHash means the hash of an uploaded blob does not match its content.
	ErrInvalidHash = errors.New("blob hash does not match its content")

	// ErrMissingBlobs means a snapshot cites blobs the server does not have.
	ErrMissingBlobs = errors.New("snapshot references missing blobs")
)
