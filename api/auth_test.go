package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"backup-server/model"
)

const (
	authTestMemberID  = "m_3f9a1c7e5b2d4a60"
	authTestMemberKey = "b3f1c2d4e5f60718293a4b5c6d7e8f90"
)

type fakeAuth struct {
	member model.Member
	err    error

	calls        int
	gotMemberID  string
	gotMemberKey string
}

func (f *fakeAuth) Authenticate(memberID, memberKey string) (model.Member, error) {
	f.calls++
	f.gotMemberID = memberID
	f.gotMemberKey = memberKey
	return f.member, f.err
}

type recordingNext struct {
	calls  int
	member model.Member
}

func (n *recordingNext) handle(w http.ResponseWriter, r *http.Request, member model.Member) {
	n.calls++
	n.member = member
	w.WriteHeader(http.StatusNoContent)
}

type authTestHeader struct {
	name   string
	header string
}

func authTestMalformedHeaders() []authTestHeader {
	id, key := authTestMemberID, authTestMemberKey
	return []authTestHeader{
		{"no header", ""},
		{"other scheme", "Bearer abc"},
		{"scheme only", "Member"},
		{"scheme followed by a space only", "Member "},
		{"two spaces after the scheme", "Member  " + id + ":" + key},
		{"tab after the scheme", "Member\t" + id + ":" + key},
		{"trailing space after the credential", "Member " + id + ":" + key + " "},
		{"id with uppercase letters", "Member m_3F9A1C7E5B2D4A60:" + key},
		{"id too short", "Member m_3f9a1c7e5b2d4a6:" + key},
		{"id too long", "Member m_3f9a1c7e5b2d4a601:" + key},
		{"id without the m_ prefix", "Member 3f9a1c7e5b2d4a60:" + key},
		{"empty id", "Member :" + key},
		{"key with 31 characters", "Member " + id + ":" + key[:31]},
		{"key with 33 characters", "Member " + id + ":" + key + "0"},
		{"key with uppercase letters", "Member " + id + ":" + strings.ToUpper(key)},
		{"key with a letter outside a-f", "Member " + id + ":g" + key[1:]},
		{"empty key", "Member " + id + ":"},
		{"credential without a colon", "Member " + id + key},
		{"credential with two colons", "Member " + id + ":" + key + ":" + key},
	}
}

func serveAuthTestRequest(handler http.Handler, authorization string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/v1/snapshots", nil)
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestRequireMemberAcceptsValidHeader(t *testing.T) {
	credential := authTestMemberID + ":" + authTestMemberKey
	tests := []struct {
		name   string
		scheme string
	}{
		{"canonical scheme", "Member"},
		{"lowercase scheme", "member"},
		{"uppercase scheme", "MEMBER"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wantMember := model.Member{ID: authTestMemberID, Name: "ana"}
			auth := &fakeAuth{member: wantMember}
			next := &recordingNext{}
			handler := requireMember(auth, next.handle)

			rec := serveAuthTestRequest(handler, tt.scheme+" "+credential)

			if rec.Code != http.StatusNoContent {
				t.Errorf("status = %d, want %d", rec.Code, http.StatusNoContent)
			}
			if next.calls != 1 {
				t.Fatalf("route function was called %d times, want 1", next.calls)
			}
			if next.member != wantMember {
				t.Errorf("route function received member %+v, want %+v", next.member, wantMember)
			}
			if auth.calls != 1 {
				t.Errorf("Authenticate was called %d times, want 1", auth.calls)
			}
			if auth.gotMemberID != authTestMemberID || auth.gotMemberKey != authTestMemberKey {
				t.Errorf("Authenticate received (%q, %q), want (%q, %q)",
					auth.gotMemberID, auth.gotMemberKey, authTestMemberID, authTestMemberKey)
			}
		})
	}
}

func TestRequireMemberRejectsMalformedHeaderWithoutAuthenticating(t *testing.T) {
	for _, tt := range authTestMalformedHeaders() {
		t.Run(tt.name, func(t *testing.T) {
			auth := &fakeAuth{member: model.Member{ID: authTestMemberID}}
			next := &recordingNext{}
			handler := requireMember(auth, next.handle)

			rec := serveAuthTestRequest(handler, tt.header)

			assertRespondError(t, rec, http.StatusUnauthorized, "UNAUTHORIZED", "invalid or missing credentials")
			if auth.calls != 0 {
				t.Errorf("Authenticate was called %d times, want 0", auth.calls)
			}
			if next.calls != 0 {
				t.Errorf("route function was called %d times, want 0", next.calls)
			}
		})
	}
}

func TestRequireMemberRejectsCredentialRefusedByAuthenticator(t *testing.T) {
	tests := []struct {
		name string
		err  error
	}{
		{"unauthorized", model.ErrUnauthorized},
		{"wrapped unauthorized", fmt.Errorf("checking key: %w", model.ErrUnauthorized)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			auth := &fakeAuth{err: tt.err}
			next := &recordingNext{}
			handler := requireMember(auth, next.handle)

			rec := serveAuthTestRequest(handler, "Member "+authTestMemberID+":"+authTestMemberKey)

			assertRespondError(t, rec, http.StatusUnauthorized, "UNAUTHORIZED", "invalid or missing credentials")
			if auth.calls != 1 {
				t.Errorf("Authenticate was called %d times, want 1", auth.calls)
			}
			if next.calls != 0 {
				t.Errorf("route function was called %d times, want 0", next.calls)
			}
		})
	}
}

func TestRequireMemberUnexpectedAuthenticatorErrorIsInternalError(t *testing.T) {
	auth := &fakeAuth{err: errors.New("disk exploded at /srv/data")}
	next := &recordingNext{}
	handler := requireMember(auth, next.handle)

	rec := serveAuthTestRequest(handler, "Member "+authTestMemberID+":"+authTestMemberKey)

	assertRespondError(t, rec, http.StatusInternalServerError, "INTERNAL_ERROR", "internal error")
	if strings.Contains(rec.Body.String(), "disk exploded") {
		t.Errorf("body %q leaks the original error", rec.Body.String())
	}
	if next.calls != 0 {
		t.Errorf("route function was called %d times, want 0", next.calls)
	}
}

func TestRequireMemberEveryUnauthorizedResponseIsIdentical(t *testing.T) {
	type attempt struct {
		name          string
		header        string
		authenticator *fakeAuth
	}
	validHeader := "Member " + authTestMemberID + ":" + authTestMemberKey
	var attempts []attempt
	for _, malformed := range authTestMalformedHeaders() {
		attempts = append(attempts, attempt{malformed.name, malformed.header, &fakeAuth{}})
	}
	attempts = append(attempts, attempt{"refused by the authenticator", validHeader, &fakeAuth{err: model.ErrUnauthorized}})

	var referenceBody string
	var referenceType string
	for i, a := range attempts {
		rec := serveAuthTestRequest(requireMember(a.authenticator, (&recordingNext{}).handle), a.header)

		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: status = %d, want %d", a.name, rec.Code, http.StatusUnauthorized)
		}
		if i == 0 {
			referenceBody = rec.Body.String()
			referenceType = rec.Header().Get("Content-Type")
			continue
		}
		if got := rec.Body.String(); got != referenceBody {
			t.Errorf("%s: body = %q, want the same as the first case %q", a.name, got, referenceBody)
		}
		if got := rec.Header().Get("Content-Type"); got != referenceType {
			t.Errorf("%s: Content-Type = %q, want %q", a.name, got, referenceType)
		}
	}
}
