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
	"github.com/gugabfigueiredo/gg-stack/go/cli/internal/cli"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, out, errs io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	client := bookmarkapi.NewClient(bookmarkapi.Options{BaseURL: os.Getenv("BOOKMARKS_API_URL")})
	h := handler{bookmarks: client, out: out}

	program := cli.Program{
		Name:  "bookmarks",
		Notes: "Reads the API address from BOOKMARKS_API_URL (default http://localhost:8080).",
		Commands: []cli.Command{
			{Name: "add", Args: "<url>", Help: "save a page", Run: h.add},
			{Name: "get", Args: "<id>", Help: "show one bookmark", Run: h.get},
			{Name: "list", Args: "[-limit n]", Help: "show the newest bookmarks", Run: h.list},
			{Name: "export", Args: "<file>", Help: "write every bookmark to a new file", Run: h.export},
		},
	}
	return program.Run(ctx, args, errs)
}

type handler struct {
	bookmarks *bookmarkapi.Client
	out       io.Writer
}

func (h handler) add(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("%w: add takes one url, got %d", cli.ErrUsage, len(args))
	}

	b, err := h.bookmarks.Add(ctx, args[0])
	if err != nil {
		return fmt.Errorf("add %s: %w", args[0], err)
	}
	return printBookmark(h.out, b)
}

func (h handler) get(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("%w: get takes one id, got %d", cli.ErrUsage, len(args))
	}
	id, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil {
		return fmt.Errorf("%w: id %q is not a number", cli.ErrUsage, args[0])
	}

	b, err := h.bookmarks.Get(ctx, id)
	if err != nil {
		return fmt.Errorf("get %d: %w", id, err)
	}
	return printBookmark(h.out, b)
}

func (h handler) list(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("list", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	limit := flags.Int("limit", 0, "")
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("%w: list: %w", cli.ErrUsage, err)
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("%w: list takes no arguments, got %q", cli.ErrUsage, flags.Arg(0))
	}

	bms, err := h.bookmarks.List(ctx, *limit)
	if err != nil {
		return fmt.Errorf("list: %w", err)
	}
	for _, b := range bms {
		if err := printBookmark(h.out, b); err != nil {
			return err
		}
	}
	return nil
}

func (h handler) export(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("%w: export takes one file, got %d", cli.ErrUsage, len(args))
	}

	file, err := os.OpenFile(args[0], os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return fmt.Errorf("export: %w", err)
	}
	if err := writeAndClose(file, h.bookmarks.All(ctx)); err != nil {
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
