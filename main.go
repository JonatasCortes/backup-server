package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"backup-server/api"
	"backup-server/console"
	"backup-server/storage"
)

// Default values of the command-line parameters, and the timeouts of the server.
const (
	defaultDataDir = "./data"
	defaultAddr    = ":8080"

	// readHeaderTimeout only protects against connections that open and say
	// nothing. There is no ReadTimeout or WriteTimeout on purpose: they cover the
	// whole request, and a big blob over a slow connection would be cut in half.
	readHeaderTimeout = 10 * time.Second

	// shutdownTimeout is how long Ctrl+C waits for requests in progress.
	shutdownTimeout = 10 * time.Second
)

// usageText is printed to stdout by --help.
const usageText = `Usage: backup-server [--data-dir <dir>] [--addr <host:port>]
  --data-dir  folder where the server stores its data (default ./data)
  --addr      address and port to listen on (default :8080)
`

// config holds the values read from the command line.
type config struct {
	dataDir string
	addr    string
}

// app holds the real objects of the server. Everything that needs the same
// storage object (for example, the console and the API) receives the same one.
type app struct {
	members   *storage.Members
	blobs     *storage.Blobs
	snapshots *storage.Snapshots
}

// run is the single entry point of the program. main and the tests both call it.
func run(ctx context.Context, args []string, stdin io.Reader, stdout io.Writer) error {
	return nil
}

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// newApp creates the storage objects over dataDir. It fails when the data on
// disk is corrupted, so the server never starts with a broken state.
func newApp(dataDir string) (*app, error) {

	members, err := storage.NewMembers(dataDir)

	if err != nil {
		return nil, fmt.Errorf("loading members: %w", err)
	}

	blobs, err := storage.NewBlobs(dataDir)

	if err != nil {
		return nil, fmt.Errorf("preparing blob storage: %w", err)
	}

	snapshots := storage.NewSnapshots(dataDir, blobs)

	return &app{members: members, blobs: blobs, snapshots: snapshots}, nil
}

// apiDeps returns what the HTTP layer needs.
func (a *app) apiDeps() api.Deps {
	return api.Deps{Auth: a.members, BlobWriter: a.blobs, BlobReader: a.blobs,
		SnapshotCreator: a.snapshots, SnapshotStore: a.snapshots}
}

// consoleDeps returns what the host console needs.
func (a *app) consoleDeps() console.Deps {
	return console.Deps{Members: a.members}
}
