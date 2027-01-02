package main

import (
	"context"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/gugabfigueiredo/gg-stack/go/api/pkg/bookmarkapi"
	"github.com/gugabfigueiredo/gg-stack/go/cli/internal/apibookmarks"
	"github.com/gugabfigueiredo/gg-stack/go/cli/internal/cli"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, out, errs io.Writer) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	client := bookmarkapi.NewClient(bookmarkapi.Options{BaseURL: os.Getenv("BOOKMARKS_API_URL")})
	h := cli.NewHandler(apibookmarks.New(client), out)

	program := cli.Program{
		Name:  "bookmarks",
		Notes: "Reads the API address from BOOKMARKS_API_URL (default http://localhost:8080).",
		Commands: []cli.Command{
			{Name: "add", Args: "<url>", Help: "save a page", Run: h.Add},
			{Name: "get", Args: "<id>", Help: "show one bookmark", Run: h.Get},
			{Name: "list", Args: "[-limit n]", Help: "show the newest bookmarks", Run: h.List},
			{Name: "export", Args: "<file>", Help: "write every bookmark to a new file", Run: h.Export},
		},
	}
	return program.Run(ctx, args, errs)
}
