package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun_SinceWithHabit(t *testing.T) {
	cases := []struct {
		name     string
		before   int
		added    int
		expected int
	}{
		{name: "a new mistake made three times - should report each", added: 3, expected: 3},
		{name: "the package did it twice before - should report the new one", before: 2, added: 1, expected: 1},
		{name: "the package did it three times before - should follow the package", before: 3, added: 1, expected: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			write(t, "old.go", tc.before)
			git(t, "init", "-q")
			git(t, "add", ".")
			git(t, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgSign=false", "commit", "-q", "-m", "x")
			write(t, "new.go", tc.added)

			findings, err := run([]string{"."}, "HEAD", 3)
			if err != nil {
				t.Fatal(err)
			}
			if len(findings) != tc.expected {
				t.Fatalf("want %d findings, got %v", tc.expected, findings)
			}
		})
	}
}

func write(t *testing.T, file string, panics int) {
	t.Helper()
	code := "package a\n\nfunc " + strings.TrimSuffix(file, ".go") + "1() {\n" + strings.Repeat("\tpanic(1)\n", panics) + "}\n"
	if err := os.WriteFile(filepath.Join(".", file), []byte(code), 0o600); err != nil {
		t.Fatal(err)
	}
}

func git(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}
