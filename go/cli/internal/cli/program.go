package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
)

var ErrUsage = errors.New("usage")

type Command struct {
	Name string
	Args string
	Help string
	Run  func(ctx context.Context, args []string) error
}

type Program struct {
	Name     string
	Notes    string
	Commands []Command
}

// Run runs the command that args name and returns the exit code: 0 done, 1 failed, 2 wrong usage.
func (p Program) Run(ctx context.Context, args []string, errs io.Writer) int {
	err := p.run(ctx, args)
	switch {
	case err == nil:
		return 0
	case errors.Is(err, ErrUsage):
		fmt.Fprintf(errs, "%s: %v\n%s\n", p.Name, err, p.usage())
		return 2
	default:
		fmt.Fprintf(errs, "%s: %v\n", p.Name, err)
		return 1
	}
}

func (p Program) run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("%w: expected a command", ErrUsage)
	}
	for _, c := range p.Commands {
		if c.Name == args[0] {
			return c.Run(ctx, args[1:])
		}
	}
	return fmt.Errorf("%w: unknown command %q", ErrUsage, args[0])
}

func (p Program) usage() string {
	width := 0
	for _, c := range p.Commands {
		width = max(width, len(c.synopsis()))
	}

	var text strings.Builder
	fmt.Fprintf(&text, "usage: %s <command>\n\n", p.Name)
	for _, c := range p.Commands {
		fmt.Fprintf(&text, "  %-*s  %s\n", width, c.synopsis(), c.Help)
	}
	fmt.Fprintf(&text, "\n%s", p.Notes)
	return text.String()
}

func (c Command) synopsis() string {
	return strings.TrimSpace(c.Name + " " + c.Args)
}
