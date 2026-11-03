// Package console reads the commands typed by the host in the terminal where
// the server runs and executes them.
package console

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"backup-server/model"
)

const helpText = `Commands:
  add-member <name>             Register a member and show the credential (shown only once)
  list-members                  List all members
  remove-member <name> --yes    Remove a member and delete all their data
  help                          Show this list
`

// MemberRegistry is what the console needs from the member registry.
type MemberRegistry interface {
	// Add registers a member and returns it with its secret key.
	Add(ctx context.Context, name string) (model.Member, string, error)
	// List returns all members in alphabetical order.
	List() []model.Member
	// Remove deletes a member and all the member's data.
	Remove(ctx context.Context, name string) error
}

// Deps holds everything the console depends on.
type Deps struct {
	Members MemberRegistry
}

// Console reads host commands and runs them.
type Console struct {
	members MemberRegistry
	in      io.Reader
	out     io.Writer
}

// New creates a console that reads commands from in and writes results to out.
func New(deps Deps, in io.Reader, out io.Writer) *Console {
	return &Console{members: deps.Members, in: in, out: out}
}

// Run reads one command per line from the input and runs each one with Execute.
// It returns nil when the input ends or ctx is canceled, and an error only when
// reading the input fails.
func (c *Console) Run(ctx context.Context) error {
	lines := make(chan string)
	readErr := make(chan error, 1)
	done := make(chan struct{})
	defer close(done)

	// Reading the terminal blocks and cannot be interrupted, so it lives in its
	// own goroutine. It may stay blocked until the program ends, which is fine.
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(c.in)
		for sc.Scan() {
			select {
			case lines <- sc.Text():
			case <-done:
				return
			}
		}
		readErr <- sc.Err()
	}()

	for {
		fmt.Fprint(c.out, "> ")
		select {
		case <-ctx.Done():
			return nil
		case line, ok := <-lines:
			if !ok {
				if err := <-readErr; err != nil {
					return fmt.Errorf("reading commands: %w", err)
				}
				return nil
			}
			if err := c.Execute(ctx, line); err != nil {
				fmt.Fprintf(c.out, "error: %v\n", err)
			}
		}
	}
}

// Execute runs a single command line and writes its result to the output.
func (c *Console) Execute(ctx context.Context, line string) error {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return nil
	}
	args := fields[1:]

	switch strings.ToLower(fields[0]) {
	case "add-member":
		return c.addMember(ctx, args)
	case "list-members":
		return c.listMembers(args)
	case "remove-member":
		return c.removeMember(ctx, args)
	case "help":
		if len(args) != 0 {
			return errors.New("usage: help")
		}
		fmt.Fprint(c.out, helpText)
		return nil
	default:
		return fmt.Errorf("unknown command %q; type help for the list", fields[0])
	}
}

func (c *Console) addMember(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: add-member <name>")
	}
	name := args[0]

	member, key, err := c.members.Add(ctx, name)
	switch {
	case errors.Is(err, model.ErrInvalidInput):
		return errors.New(`invalid name: use 1 to 32 letters, digits, "_" or "-"`)
	case errors.Is(err, model.ErrNameInUse):
		return fmt.Errorf("member name %q is already in use", name)
	case err != nil:
		return fmt.Errorf("registering member: %w", err)
	}

	fmt.Fprintf(c.out, "Member %q registered.\n", member.Name)
	fmt.Fprintf(c.out, "Credential (shown only once): %s:%s\n", member.ID, key)
	fmt.Fprintln(c.out, "Send it to the member.")
	return nil
}

func (c *Console) listMembers(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: list-members")
	}

	members := c.members.List()
	if len(members) == 0 {
		fmt.Fprintln(c.out, "No members registered.")
		return nil
	}

	tw := tabwriter.NewWriter(c.out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tID\tCREATED")
	for _, m := range members {
		fmt.Fprintf(tw, "%s\t%s\t%s\n", m.Name, m.ID, m.CreatedAt.UTC().Format(time.RFC3339))
	}
	tw.Flush()
	return nil
}

func (c *Console) removeMember(ctx context.Context, args []string) error {
	confirmed := false
	var names []string
	for _, a := range args {
		if a == "--yes" {
			confirmed = true
		} else {
			names = append(names, a)
		}
	}
	if len(names) != 1 {
		return errors.New("usage: remove-member <name> --yes")
	}
	name := names[0]

	if !confirmed {
		fmt.Fprintf(c.out, "This will delete member %q and all their data. Nothing was removed.\n", name)
		fmt.Fprintf(c.out, "Run again with --yes to confirm: remove-member %s --yes\n", name)
		return nil
	}

	err := c.members.Remove(ctx, name)
	switch {
	case errors.Is(err, model.ErrNotFound):
		return fmt.Errorf("member %q not found", name)
	case err != nil:
		return fmt.Errorf("removing member: %w", err)
	}

	fmt.Fprintf(c.out, "Member %q removed.\n", name)
	return nil
}
