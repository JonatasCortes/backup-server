package console

import (
	"bytes"
	"context"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"backup-server/model"
)

const (
	fakeID  = "m_3f9a1c7e5b2d4a60"
	fakeKey = "b3f1c2d4e5f60718293a4b5c6d7e8f90"
)

// fakeRegistry is an in-memory MemberRegistry that returns the errors a test
// configures and records which methods were called.
type fakeRegistry struct {
	members   []model.Member
	addErr    error
	removeErr error

	added     []string
	removed   []string
	listCalls int
}

func (f *fakeRegistry) Add(_ context.Context, name string) (model.Member, string, error) {
	f.added = append(f.added, name)
	if f.addErr != nil {
		return model.Member{}, "", f.addErr
	}
	return model.Member{ID: fakeID, Name: name, CreatedAt: time.Now()}, fakeKey, nil
}

func (f *fakeRegistry) List() []model.Member {
	f.listCalls++
	return f.members
}

func (f *fakeRegistry) Remove(_ context.Context, name string) error {
	f.removed = append(f.removed, name)
	return f.removeErr
}

func twoMembers() []model.Member {
	return []model.Member{
		{ID: "m_3f9a1c7e5b2d4a60", Name: "Ana", CreatedAt: time.Date(2026, 10, 16, 14, 0, 0, 0, time.UTC)},
		{ID: "m_0a1b2c3d4e5f6071", Name: "Bia", CreatedAt: time.Date(2026, 10, 16, 12, 30, 0, 0, time.FixedZone("BRT", -3*3600))},
	}
}

func TestExecute(t *testing.T) {
	errBoom := errors.New("disk exploded")

	tests := []struct {
		name  string
		line  string
		setup func(r *fakeRegistry)

		wantErr     string // substring of the error; empty means no error
		wantErrIs   error
		wantOut     []string // substrings the output must contain
		check       func(t *testing.T, out string)
		wantAdded   []string
		wantRemoved []string
		wantLists   int
	}{
		{
			name:      "add-member shows the credential",
			line:      "add-member Ana",
			wantAdded: []string{"Ana"},
			check: func(t *testing.T, out string) {
				want := "Member \"Ana\" registered.\n" +
					"Credential (shown only once): " + fakeID + ":" + fakeKey + "\n" +
					"Send it to the member.\n"
				if out != want {
					t.Errorf("output = %q, want %q", out, want)
				}
			},
		},
		{
			name:      "add-member with extra spaces",
			line:      "   add-member    Ana  ",
			wantAdded: []string{"Ana"},
			wantOut:   []string{"Credential (shown only once): " + fakeID + ":" + fakeKey},
		},
		{name: "add-member without name", line: "add-member", wantErr: "usage"},
		{name: "add-member with two names", line: "add-member Ana Bia", wantErr: "usage"},
		{
			name:      "add-member name already in use",
			line:      "add-member Ana",
			setup:     func(r *fakeRegistry) { r.addErr = model.ErrNameInUse },
			wantErr:   "already in use",
			wantAdded: []string{"Ana"},
		},
		{
			name:      "add-member invalid name",
			line:      "add-member x!",
			setup:     func(r *fakeRegistry) { r.addErr = model.ErrInvalidInput },
			wantErr:   "invalid name",
			wantAdded: []string{"x!"},
		},
		{
			name:      "add-member unexpected error is wrapped",
			line:      "add-member Ana",
			setup:     func(r *fakeRegistry) { r.addErr = errBoom },
			wantErrIs: errBoom,
			wantAdded: []string{"Ana"},
		},
		{
			name:      "list-members with two members",
			line:      "list-members",
			setup:     func(r *fakeRegistry) { r.members = twoMembers() },
			wantLists: 1,
			check: func(t *testing.T, out string) {
				lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
				if len(lines) != 3 {
					t.Fatalf("got %d lines, want 3 (header + 2): %q", len(lines), out)
				}
				want := [][]string{
					{"NAME", "ID", "CREATED"},
					{"Ana", "m_3f9a1c7e5b2d4a60", "2026-10-16T14:00:00Z"},
					{"Bia", "m_0a1b2c3d4e5f6071", "2026-10-16T15:30:00Z"},
				}
				for i, l := range lines {
					if got := strings.Fields(l); !reflect.DeepEqual(got, want[i]) {
						t.Errorf("line %d fields = %v, want %v", i, got, want[i])
					}
				}
			},
		},
		{
			name:      "list-members without members",
			line:      "list-members",
			wantLists: 1,
			check: func(t *testing.T, out string) {
				if got := strings.TrimSpace(out); got != "No members registered." {
					t.Errorf("output = %q, want %q", out, "No members registered.")
				}
			},
		},
		{name: "list-members with argument", line: "list-members extra", wantErr: "usage"},
		{
			name:    "remove-member without --yes removes nothing",
			line:    "remove-member Ana",
			wantOut: []string{"Nothing was removed", "remove-member Ana --yes"},
		},
		{
			name:        "remove-member with --yes after the name",
			line:        "remove-member Ana --yes",
			wantRemoved: []string{"Ana"},
			check: func(t *testing.T, out string) {
				if got := strings.TrimSpace(out); got != `Member "Ana" removed.` {
					t.Errorf("output = %q", out)
				}
			},
		},
		{
			name:        "remove-member with --yes before the name",
			line:        "remove-member --yes Ana",
			wantRemoved: []string{"Ana"},
			wantOut:     []string{`Member "Ana" removed.`},
		},
		{
			name:        "remove-member not found",
			line:        "remove-member Ana --yes",
			setup:       func(r *fakeRegistry) { r.removeErr = model.ErrNotFound },
			wantErr:     "not found",
			wantRemoved: []string{"Ana"},
		},
		{
			name:        "remove-member unexpected error is wrapped",
			line:        "remove-member Ana --yes",
			setup:       func(r *fakeRegistry) { r.removeErr = errBoom },
			wantErrIs:   errBoom,
			wantRemoved: []string{"Ana"},
		},
		{name: "remove-member without name", line: "remove-member", wantErr: "usage"},
		{name: "remove-member with only --yes", line: "remove-member --yes", wantErr: "usage"},
		{name: "remove-member with two names", line: "remove-member Ana Bia --yes", wantErr: "usage"},
		{
			name:    "help lists the commands",
			line:    "help",
			wantOut: []string{"add-member", "list-members", "remove-member", "help"},
		},
		{name: "help with argument", line: "help extra", wantErr: "usage"},
		{name: "empty line", line: "", check: expectEmpty},
		{name: "line with only spaces", line: "   \t  ", check: expectEmpty},
		{name: "unknown command", line: "foo", wantErr: "unknown command"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reg := &fakeRegistry{}
			if tt.setup != nil {
				tt.setup(reg)
			}
			var out bytes.Buffer
			c := New(Deps{Members: reg}, strings.NewReader(""), &out)

			err := c.Execute(context.Background(), tt.line)

			switch {
			case tt.wantErr != "":
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("error = %v, want it to contain %q", err, tt.wantErr)
				}
			case tt.wantErrIs != nil:
				if !errors.Is(err, tt.wantErrIs) {
					t.Errorf("error = %v, want errors.Is %v", err, tt.wantErrIs)
				}
			default:
				if err != nil {
					t.Errorf("unexpected error: %v", err)
				}
			}
			for _, s := range tt.wantOut {
				if !strings.Contains(out.String(), s) {
					t.Errorf("output = %q, want it to contain %q", out.String(), s)
				}
			}
			if tt.check != nil {
				tt.check(t, out.String())
			}
			if !reflect.DeepEqual(reg.added, tt.wantAdded) {
				t.Errorf("Add calls = %v, want %v", reg.added, tt.wantAdded)
			}
			if !reflect.DeepEqual(reg.removed, tt.wantRemoved) {
				t.Errorf("Remove calls = %v, want %v", reg.removed, tt.wantRemoved)
			}
			if reg.listCalls != tt.wantLists {
				t.Errorf("List calls = %d, want %d", reg.listCalls, tt.wantLists)
			}
			// The key is a secret: it may only appear after a successful add-member.
			if err != nil && strings.Contains(err.Error(), fakeKey) {
				t.Errorf("error message leaks the key: %v", err)
			}
		})
	}
}

func expectEmpty(t *testing.T, out string) {
	t.Helper()
	if out != "" {
		t.Errorf("output = %q, want empty", out)
	}
}

func TestRun(t *testing.T) {
	errRead := errors.New("terminal broke")

	tests := []struct {
		name string
		// input returns the reader the console reads from. cancelAfter, when
		// positive, cancels the context after that delay.
		input       func(t *testing.T) io.Reader
		cancelAfter time.Duration
		wantErrIs   error
		wantOut     []string
	}{
		{
			name: "runs each line until the input ends",
			input: func(*testing.T) io.Reader {
				return strings.NewReader("help\nadd-member Ana\nlist-members\n")
			},
			wantOut: []string{"> ", "Commands:", fakeID + ":" + fakeKey, "NAME"},
		},
		{
			name: "a failing command does not stop the console",
			input: func(*testing.T) io.Reader {
				return strings.NewReader("foo\nhelp\n")
			},
			wantOut: []string{"error: unknown command", "Commands:"},
		},
		{
			name: "windows line endings",
			input: func(*testing.T) io.Reader {
				return strings.NewReader("help\r\nadd-member Ana\r\n")
			},
			wantOut: []string{"Commands:", fakeID + ":" + fakeKey},
		},
		{
			name: "canceled context stops a silent input",
			input: func(t *testing.T) io.Reader {
				pr, pw := io.Pipe()
				t.Cleanup(func() { pw.Close() })
				return pr
			},
			cancelAfter: 20 * time.Millisecond,
		},
		{
			name: "read failure is returned",
			input: func(*testing.T) io.Reader {
				return iotest.ErrReader(errRead)
			},
			wantErrIs: errRead,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tt.cancelAfter > 0 {
				time.AfterFunc(tt.cancelAfter, cancel)
			}

			var out bytes.Buffer
			c := New(Deps{Members: &fakeRegistry{members: twoMembers()}}, tt.input(t), &out)

			result := make(chan error, 1)
			go func() { result <- c.Run(ctx) }()

			var err error
			select {
			case err = <-result:
			case <-time.After(time.Second):
				t.Fatal("Run did not return within 1 second")
			}

			if tt.wantErrIs != nil {
				if !errors.Is(err, tt.wantErrIs) {
					t.Errorf("Run() error = %v, want errors.Is %v", err, tt.wantErrIs)
				}
			} else if err != nil {
				t.Errorf("Run() error = %v, want nil", err)
			}
			for _, s := range tt.wantOut {
				if !strings.Contains(out.String(), s) {
					t.Errorf("output = %q, want it to contain %q", out.String(), s)
				}
			}
		})
	}
}
