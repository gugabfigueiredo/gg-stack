package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"iter"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"github.com/gugabfigueiredo/gg-stack/go/api/pkg/bookmarkapi"
)

const usage = `usage: bookmarks <command>

  add <url>        save a page
  get <id>         show one bookmark
  list [-limit n]  show the newest bookmarks
  export <file>    write every bookmark to a new file

Reads the API address from BOOKMARKS_API_URL (default http://localhost:8080).`

var errUsage = errors.New("usage")

func main() {
	err := run(os.Args[1:], os.Stdout)
	switch {
	case err == nil:
	case errors.Is(err, errUsage):
		fmt.Fprintf(os.Stderr, "bookmarks: %v\n%s\n", err, usage)
		os.Exit(2)
	default:
		fmt.Fprintln(os.Stderr, "bookmarks:", err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("%w: expected a command", errUsage)
	}

	var command func(context.Context, *bookmarkapi.Client, []string, io.Writer) error
	switch args[0] {
	case "add":
		command = add
	case "get":
		command = get
	case "list":
		command = list
	case "export":
		command = export
	default:
		return fmt.Errorf("%w: unknown command %q", errUsage, args[0])
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	client := bookmarkapi.NewClient(bookmarkapi.Options{BaseURL: os.Getenv("BOOKMARKS_API_URL")})
	return command(ctx, client, args[1:], out)
}

func add(ctx context.Context, client *bookmarkapi.Client, args []string, out io.Writer) error {
	if len(args) != 1 {
		return fmt.Errorf("%w: add takes one url, got %d", errUsage, len(args))
	}

	b, err := client.Add(ctx, args[0])
	if err != nil {
		return fmt.Errorf("add %s: %w", args[0], err)
	}
	return printBookmark(out, b)
}

func get(ctx context.Context, client *bookmarkapi.Client, args []string, out io.Writer) error {
	if len(args) != 1 {
		return fmt.Errorf("%w: get takes one id, got %d", errUsage, len(args))
	}
	id, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil {
		return fmt.Errorf("%w: id %q is not a number", errUsage, args[0])
	}

	b, err := client.Get(ctx, id)
	if err != nil {
		return fmt.Errorf("get %d: %w", id, err)
	}
	return printBookmark(out, b)
}

func list(ctx context.Context, client *bookmarkapi.Client, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("list", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	limit := flags.Int("limit", 0, "")
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("%w: list: %w", errUsage, err)
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("%w: list takes no arguments, got %q", errUsage, flags.Arg(0))
	}

	bms, err := client.List(ctx, *limit)
	if err != nil {
		return fmt.Errorf("list: %w", err)
	}
	for _, b := range bms {
		if err := printBookmark(out, b); err != nil {
			return err
		}
	}
	return nil
}

func export(ctx context.Context, client *bookmarkapi.Client, args []string, out io.Writer) error {
	if len(args) != 1 {
		return fmt.Errorf("%w: export takes one file, got %d", errUsage, len(args))
	}

	file, err := os.OpenFile(args[0], os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return fmt.Errorf("export: %w", err)
	}
	if err := writeAndClose(file, client.All(ctx)); err != nil {
		return errors.Join(fmt.Errorf("export to %s: %w", args[0], err), os.Remove(args[0]))
	}
	return nil
}

func writeAndClose(file io.WriteCloser, bookmarks iter.Seq2[bookmarkapi.Bookmark, error]) error {
	writeErr := printAll(file, bookmarks)
	return errors.Join(writeErr, file.Close())
}

func printAll(out io.Writer, bookmarks iter.Seq2[bookmarkapi.Bookmark, error]) error {
	for b, err := range bookmarks {
		if err != nil {
			return err
		}
		if err := printBookmark(out, b); err != nil {
			return err
		}
	}
	return nil
}

func printBookmark(out io.Writer, b bookmarkapi.Bookmark) error {
	if _, err := fmt.Fprintf(out, "%d\t%s\t%s\n", b.ID, b.Title, b.URL); err != nil {
		return fmt.Errorf("print bookmark %d: %w", b.ID, err)
	}
	return nil
}
