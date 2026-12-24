package setup

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// Check looks at one thing that has to be true before anything is changed. It changes nothing itself.
// It is skipped when a check it needs, listed before it, didn't pass.
type Check struct {
	Name  string
	Needs []string
	Run   func(ctx context.Context) error
	Hint  string
}

// Finding is a check that didn't pass, and what to do about it.
type Finding struct {
	Check  string
	Reason error
	Hint   string
}

// NotReadyError holds everything that has to be fixed first.
type NotReadyError struct {
	Findings []Finding
}

func (e *NotReadyError) Error() string {
	lines := make([]string, len(e.Findings))
	for i, f := range e.Findings {
		lines[i] = fmt.Sprintf("%s: %v", f.Check, f.Reason)
		if f.Hint != "" {
			lines[i] += " (" + f.Hint + ")"
		}
	}
	return "not ready: " + strings.Join(lines, "; ")
}

// Verify runs every check, so that all there is to fix is known at once.
func Verify(ctx context.Context, checks []Check) error {
	var findings []Finding
	passed := make(map[string]bool, len(checks))
	for _, c := range checks {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("check %s: %w", c.Name, err)
		}
		for _, need := range c.Needs {
			if _, listed := passed[need]; !listed {
				return fmt.Errorf("check %s needs %s, which isn't listed before it", c.Name, need)
			}
		}
		passed[c.Name] = false
		if slices.ContainsFunc(c.Needs, func(need string) bool { return !passed[need] }) {
			continue
		}
		if err := c.Run(ctx); err != nil {
			findings = append(findings, Finding{Check: c.Name, Reason: err, Hint: c.Hint})
			continue
		}
		passed[c.Name] = true
	}
	if len(findings) > 0 {
		return &NotReadyError{Findings: findings}
	}
	return nil
}
