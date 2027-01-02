package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"iter"
	"os"
	"strconv"
)

type Bookmark struct {
	ID    int64
	URL   string
	Title string
}

type Bookmarks interface {
	Add(ctx context.Context, pageURL string) (Bookmark, error)
	Get(ctx context.Context, id int64) (Bookmark, error)
	List(ctx context.Context, limit int) ([]Bookmark, error)
	All(ctx context.Context) iter.Seq2[Bookmark, error]
}

type Handler struct {
	bookmarks Bookmarks
	out       io.Writer
}

func NewHandler(bookmarks Bookmarks, out io.Writer) *Handler {
	return &Handler{bookmarks: bookmarks, out: out}
}

func (h *Handler) Add(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("%w: add takes one url, got %d", errUsage, len(args))
	}

	b, err := h.bookmarks.Add(ctx, args[0])
	if err != nil {
		return fmt.Errorf("add %s: %w", args[0], err)
	}
	return printBookmark(h.out, b)
}

func (h *Handler) Get(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("%w: get takes one id, got %d", errUsage, len(args))
	}
	id, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil {
		return fmt.Errorf("%w: id %q is not a number", errUsage, args[0])
	}

	b, err := h.bookmarks.Get(ctx, id)
	if err != nil {
		return fmt.Errorf("get %d: %w", id, err)
	}
	return printBookmark(h.out, b)
}

func (h *Handler) List(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("list", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	limit := flags.Int("limit", 0, "")
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("%w: list: %w", errUsage, err)
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("%w: list takes no arguments, got %q", errUsage, flags.Arg(0))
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

func (h *Handler) Export(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("%w: export takes one file, got %d", errUsage, len(args))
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

func writeAndClose(file io.WriteCloser, bookmarks iter.Seq2[Bookmark, error]) error {
	writeErr := printAll(file, bookmarks)
	return errors.Join(writeErr, file.Close())
}

func printAll(out io.Writer, bookmarks iter.Seq2[Bookmark, error]) error {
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

func printBookmark(out io.Writer, b Bookmark) error {
	if _, err := fmt.Fprintf(out, "%d\t%s\t%s\n", b.ID, b.Title, b.URL); err != nil {
		return fmt.Errorf("print bookmark %d: %w", b.ID, err)
	}
	return nil
}
