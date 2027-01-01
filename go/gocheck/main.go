package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var hunkRe = regexp.MustCompile(`(?m)^@@ -\S+ \+(\d+)(?:,(\d+))? @@`)

func main() {
	dir := flag.String("C", "", "change to directory before checking")
	since := flag.String("since", "", "check only lines added since this git ref (plus untracked .go files)")
	habit := flag.Int("habit", 0, "suppress rules already broken at least N times in the package, with -since before that ref (0 = report all)")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: gocheck [-C <dir>] [-since <git-ref>] [-habit <N>] [path ...]")
		flag.PrintDefaults()
	}
	flag.Parse()

	if *dir != "" {
		if err := os.Chdir(*dir); err != nil {
			fmt.Fprintf(os.Stderr, "gocheck: %v\n", err)
			os.Exit(2)
		}
	}

	targets := flag.Args()
	if len(targets) == 0 {
		targets = []string{"."}
	}

	findings, err := run(targets, *since, *habit)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gocheck: %v\n", err)
		os.Exit(2)
	}
	for _, f := range findings {
		fmt.Println(f.String())
	}
	if len(findings) > 0 {
		os.Exit(1)
	}
}

func run(targets []string, since string, habitThreshold int) ([]Finding, error) {
	var all []Finding
	for _, target := range targets {
		found, err := CheckPath(target)
		if err != nil {
			return nil, err
		}
		all = append(all, found...)
	}
	old := all
	if since != "" {
		added, err := addedLinesSince(since)
		if err != nil {
			return nil, err
		}
		old, all = splitByAdded(all, added)
	}
	if habitThreshold > 0 {
		all = filterByHabit(all, old, habitThreshold)
	}
	return all, nil
}

func addedLinesSince(ref string) (map[string]map[int]bool, error) {
	out, err := exec.Command("git", "diff", "--relative", "-U0", ref, "--", "*.go").Output()
	if err != nil {
		return nil, fmt.Errorf("git diff %s: %w", ref, err)
	}
	added := parseDiffLines(string(out))

	untracked, err := exec.Command("git", "ls-files", "--others", "--exclude-standard", "--", "*.go").Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-files: %w", err)
	}
	for _, file := range strings.Split(strings.TrimSpace(string(untracked)), "\n") {
		if file == "" {
			continue
		}
		added[filepath.Clean(file)] = nil
	}
	return added, nil
}

func parseDiffLines(diff string) map[string]map[int]bool {
	added := map[string]map[int]bool{}
	var current string
	for _, line := range strings.Split(diff, "\n") {
		if strings.HasPrefix(line, "+++ b/") {
			current = filepath.Clean(strings.TrimPrefix(line, "+++ b/"))
			if _, ok := added[current]; !ok {
				added[current] = map[int]bool{}
			}
			continue
		}
		if current == "" || !strings.HasPrefix(line, "@@ ") {
			continue
		}
		m := hunkRe.FindStringSubmatch(line)
		if len(m) < 2 {
			continue
		}
		start, _ := strconv.Atoi(m[1])
		count := 1
		if m[2] != "" {
			count, _ = strconv.Atoi(m[2])
		}
		for i := 0; i < count; i++ {
			added[current][start+i] = true
		}
	}
	return added
}

func splitByAdded(findings []Finding, added map[string]map[int]bool) (old, fresh []Finding) {
	for _, f := range findings {
		lines, ok := added[filepath.Clean(f.File)]
		if ok && (lines == nil || lines[f.Line]) {
			fresh = append(fresh, f)
		} else {
			old = append(old, f)
		}
	}
	return old, fresh
}

func filterByHabit(findings, old []Finding, threshold int) []Finding {
	counts := map[string]map[string]int{}
	for _, f := range old {
		dir := filepath.Dir(f.File)
		if counts[dir] == nil {
			counts[dir] = map[string]int{}
		}
		counts[dir][f.Rule]++
	}
	var kept []Finding
	for _, f := range findings {
		if counts[filepath.Dir(f.File)][f.Rule] < threshold {
			kept = append(kept, f)
		}
	}
	return kept
}
