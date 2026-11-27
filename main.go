package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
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
	cfg, err := parseArgs(args, stdout)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}

	a, err := newApp(cfg.dataDir)
	if err != nil {
		return err
	}

	// Listening here (and not inside ListenAndServe) makes a "port in use" error
	// show up right away, and lets --addr 127.0.0.1:0 pick a free port, which the
	// line below reports.
	ln, err := net.Listen("tcp", cfg.addr)
	if err != nil {
		return fmt.Errorf("listening on %q: %w", cfg.addr, err)
	}
	defer ln.Close()

	// After these lines only the console writes to stdout; run logs with slog.
	_, _ = fmt.Fprintf(stdout, "Listening on %s (data dir: %s)\n", ln.Addr(), cfg.dataDir)
	_, _ = fmt.Fprintln(stdout, "Type help for the list of commands.")

	// The server does not depend on the console: if it fails, or if the terminal
	// closes (stdin ends), the API keeps answering. run does not wait for this
	// goroutine either: it may be stuck reading the keyboard, which is fine
	// because the program is ending.
	go func() {
		if err := console.New(a.consoleDeps(), stdin, stdout).Run(ctx); err != nil {
			slog.Error("console stopped", "error", err)
		}
	}()

	// No ReadTimeout or WriteTimeout (see readHeaderTimeout).
	srv := &http.Server{
		Handler:           api.NewHandler(a.apiDeps()),
		ReadHeaderTimeout: readHeaderTimeout,
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	select {
	case err := <-serveErr:
		// Serve only returns on its own when something failed.
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serving: %w", err)
		}
		return nil
	case <-ctx.Done():
		shutdown(srv)
		return nil
	}
}

// shutdown stops srv gracefully: it stops accepting connections and waits up to
// shutdownTimeout for the requests in progress. Whatever is left is cut off.
func shutdown(srv *http.Server) {
	// A new context: the one of run is already canceled.
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		slog.Warn("shutdown timed out, closing connections", "error", err)
		_ = srv.Close()
	}
}

// parseArgs reads the command-line parameters (args does not include the program
// name). It returns flag.ErrHelp when -h or --help was given, after printing the
// usage text to stdout. The flag package never prints errors or exits by itself:
// the caller shows the returned error.
func parseArgs(args []string, stdout io.Writer) (config, error) {
	cfg := config{}

	fs := flag.NewFlagSet("backup-server", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() { _, _ = io.WriteString(stdout, usageText) }
	fs.StringVar(&cfg.dataDir, "data-dir", defaultDataDir, "folder where the server stores its data")
	fs.StringVar(&cfg.addr, "addr", defaultAddr, "address and port to listen on")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return config{}, err
		}
		return config{}, fmt.Errorf("parsing arguments: %w", err)
	}
	if fs.NArg() > 0 {
		return config{}, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	return cfg, nil
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx, os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		stop()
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
