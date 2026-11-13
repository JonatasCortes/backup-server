package api

import (
	"net/http"
	"strings"

	"backup-server/model"
)

const memberAuthScheme = "Member"

// Authenticator checks a member's credential.
type Authenticator interface {
	Authenticate(memberID, memberKey string) (model.Member, error)
}

// memberHandler is a route function that already knows which member is calling.
type memberHandler func(w http.ResponseWriter, r *http.Request, member model.Member)

// requireMember returns a handler that authenticates the Authorization header
// and, on success, calls next with the member. Every failure is the same 401.
func requireMember(auth Authenticator, next memberHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		memberID, memberKey, ok := parseMemberCredential(r.Header.Get("Authorization"))
		if !ok {
			writeServiceError(w, r, model.ErrUnauthorized)
			return
		}
		member, err := auth.Authenticate(memberID, memberKey)
		if err != nil {
			writeServiceError(w, r, err)
			return
		}
		next(w, r, member)
	}
}

func parseMemberCredential(header string) (memberID, memberKey string, ok bool) {
	scheme, credential, found := strings.Cut(header, " ")
	if !found || !strings.EqualFold(scheme, memberAuthScheme) {
		return "", "", false
	}
	memberID, memberKey, found = strings.Cut(credential, ":")
	if !found || !model.ValidMemberID(memberID) || !model.ValidMemberKey(memberKey) {
		return "", "", false
	}
	return memberID, memberKey, true
}
