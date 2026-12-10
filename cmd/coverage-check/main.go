// Command coverage-check fails when the statement coverage recorded in a Go
// cover profile is below a threshold. It is the gate CI and `make coverage`
// share, so the bar cannot be lowered by editing a threshold in place without
// running it.
//
// Usage:
//
//	coverage-check -min 80 -go go.cover.out
//
// The report is the raw profile `go test -coverprofile` writes, not the text
// `go tool cover -func` prints: that text rounds the percentage to one decimal,
// so a real 79.96% would print as 80.0% and clear a bar it missed. This reads
// the per-block statement counts instead, merges the duplicate blocks a
// multi-package run appends, and judges the exact ratio covered/total. It also
// prints the numerator and denominator, so the figure is reproducible from the
// report and not a bare number.
//
// The metric is Go statement coverage, not line coverage: the profile counts
// executable statements per block, which is the number the toolchain produces.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// profileBlock is one row of the cover profile: "file:start,end numStmt count".
var profileBlock = regexp.MustCompile(`^(.+):(\d+\.\d+),(\d+\.\d+) (\d+) (\d+)$`)

// blockKey identifies one counted region, so the duplicate rows a
// multi-package run appends merge into a single block.
type blockKey struct {
	file  string
	start string
	end   string
}

func main() {
	min := flag.Float64("min", 80, "minimum coverage percent for both gates")
	goProfile := flag.String("go", "", "go cover profile from go test -coverprofile")
	jsLcov := flag.String("js-lcov", "", "lcov report the Node test run writes")
	jsAssetsDir := flag.String("js-assets-dir", "assets", "assets directory the window ships; its .js files, found recursively, are the denominator")
	flag.Parse()

	if *goProfile == "" && *jsLcov == "" {
		fmt.Fprintln(os.Stderr, "coverage-check: give -go or -js-lcov")
		os.Exit(2)
	}

	if *goProfile != "" {
		perFile, err := readProfile(*goProfile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "coverage-check: %v\n", err)
			os.Exit(2)
		}
		covered, total := perFile.total()
		fmt.Printf("coverage-check: Go production statement coverage %d/%d = %.4f%% (threshold %.0f%%)\n",
			covered, total, percent(covered, total), *min)
		for _, name := range perFile.files() {
			c, t := perFile.get(name)
			fmt.Printf("coverage-check:   %-32s %5d/%-5d %7.2f%%\n", short(name), c, t, percent(c, t))
		}
		if percent(covered, total) < *min {
			fmt.Fprintf(os.Stderr, "coverage-check: Go coverage %.4f%% (%d/%d) is below the %.0f%% threshold\n",
				percent(covered, total), covered, total, *min)
			os.Exit(1)
		}
	}

	if *jsLcov != "" {
		// The denominator is every .js asset the window ships, walked recursively
		// from the same assets directory packaging reads. A fixed list would let a
		// newly added asset stay off the denominator; walking the tree keeps the
		// gate's set equal to the set the package carries, and names use the same
		// assets/... form the lcov report and the archive entries use.
		shipped, err := jsAssetsUnder(*jsAssetsDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "coverage-check: %v\n", err)
			os.Exit(2)
		}
		if len(shipped) == 0 {
			fmt.Fprintln(os.Stderr, "coverage-check: the assets directory carries no .js asset to measure")
			os.Exit(2)
		}
		if err := checkJS(*jsLcov, shipped, *min); err != nil {
			fmt.Fprintf(os.Stderr, "coverage-check: %v\n", err)
			os.Exit(1)
		}
	}
}

// jsFile is one shipped JS file's line coverage from the lcov report.
type jsFile struct {
	name    string
	covered int
	total   int
}

// checkJS judges the Node gate on raw line counts and refuses the run when a
// shipped JS asset the window loads never appears in the report. A file the test
// run did not load would otherwise leave the denominator silently smaller, so a
// new asset could ship uncovered and the bar still clear.
func checkJS(lcovPath string, shipped []string, min float64) error {
	report, err := os.Open(lcovPath)
	if err != nil {
		return err
	}
	defer report.Close()

	var (
		files  []jsFile
		inFile = -1
	)
	rows := bufio.NewScanner(report)
	for rows.Scan() {
		line := rows.Text()
		switch {
		case strings.HasPrefix(line, "SF:"):
			files = append(files, jsFile{name: strings.TrimPrefix(line, "SF:")})
			inFile = len(files) - 1
		case strings.HasPrefix(line, "LF:") && inFile >= 0:
			fmt.Sscanf(line, "LF:%d", &files[inFile].total)
		case strings.HasPrefix(line, "LH:") && inFile >= 0:
			fmt.Sscanf(line, "LH:%d", &files[inFile].covered)
		case line == "end_of_record":
			inFile = -1
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	loaded := map[string]jsFile{}
	for _, file := range files {
		loaded[file.name] = file
	}

	covered, total := 0, 0
	fmt.Printf("coverage-check: Node production line coverage (threshold %.0f%%)\n", min)
	for _, name := range shipped {
		name = strings.TrimSpace(name)
		file, ok := loaded[name]
		if !ok {
			return fmt.Errorf("shipped asset %s was never loaded by the test run; the bar would clear a file it never measured", name)
		}
		covered += file.covered
		total += file.total
		fmt.Printf("coverage-check:   %-32s %5d/%-5d %7.2f%%\n", name, file.covered, file.total, percent(file.covered, file.total))
	}
	fmt.Printf("coverage-check: Node total %d/%d = %.4f%%\n", covered, total, percent(covered, total))
	if percent(covered, total) < min {
		return fmt.Errorf("Node coverage %.4f%% (%d/%d) is below the %.0f%% threshold", percent(covered, total), covered, total, min)
	}
	return nil
}

// jsAssetsUnder walks the assets directory recursively and returns every .js
// file's package-relative name, the same assets/... form the archive entries
// and the lcov report use. Walking rather than holding a fixed list keeps the
// gate's denominator equal to the set the package carries: a newly added asset
// enters the denominator and, if the test run never loads it, fails the gate.
func jsAssetsUnder(dir string) ([]string, error) {
	base := filepath.Clean(dir)
	var names []string
	err := filepath.WalkDir(base, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if !strings.HasSuffix(entry.Name(), ".js") {
			return nil
		}
		// Names take the same assets/... form the archive entries and the lcov
		// report use, so the walked set compares against the report directly,
		// whether dir was given relative or absolute.
		relative, relErr := filepath.Rel(base, name)
		if relErr != nil {
			return relErr
		}
		names = append(names, filepath.ToSlash(filepath.Base(base)+"/"+relative))
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list the shipped .js assets under %s: %w", dir, err)
	}
	sort.Strings(names)
	return names, nil
}

// fileCounts is a file -> (covered, total) table that keeps insertion order.
type fileCounts struct {
	order []string
	per   map[string][2]int
}

func newFileCounts() *fileCounts { return &fileCounts{per: map[string][2]int{}} }

// addBlock records one block's statement count and whether it executed.
func (c *fileCounts) addBlock(file string, numStmt, hits int) {
	if _, seen := c.per[file]; !seen {
		c.order = append(c.order, file)
	}
	prev := c.per[file]
	next := [2]int{prev[0], prev[1] + numStmt}
	if hits > 0 {
		next[0] += numStmt
	}
	c.per[file] = next
}

func (c *fileCounts) get(file string) (int, int) { v := c.per[file]; return v[0], v[1] }

func (c *fileCounts) files() []string {
	out := append([]string(nil), c.order...)
	sort.Strings(out)
	return out
}

func (c *fileCounts) total() (int, int) {
	covered, total := 0, 0
	for _, name := range c.order {
		cv, tv := c.get(name)
		covered += cv
		total += tv
	}
	return covered, total
}

// readProfile merges the profile into one row per block and returns the per-file
// covered/total statement table. A multi-package profile repeats a block once per
// counted package; the largest statement count wins and the block counts as
// covered when any run executed it.
func readProfile(path string) (*fileCounts, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	numStmt := map[blockKey]int{}
	hits := map[blockKey]int{}
	rows := bufio.NewScanner(file)
	for rows.Scan() {
		m := profileBlock.FindStringSubmatch(rows.Text())
		if m == nil {
			continue // the "mode: ..." header and any blank line
		}
		n, err := strconv.Atoi(m[4])
		if err != nil {
			return nil, fmt.Errorf("bad statement count in %q", m[0])
		}
		h, err := strconv.Atoi(m[5])
		if err != nil {
			return nil, fmt.Errorf("bad hit count in %q", m[0])
		}
		key := blockKey{file: m[1], start: m[2], end: m[3]}
		if n > numStmt[key] {
			numStmt[key] = n
		}
		if h > hits[key] {
			hits[key] = h
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(numStmt) == 0 {
		return nil, fmt.Errorf("%s has no blocks; is it a go cover profile?", path)
	}

	table := newFileCounts()
	for key, n := range numStmt {
		table.addBlock(key.file, n, hits[key])
	}
	return table, nil
}

func percent(covered, total int) float64 {
	if total == 0 {
		return 0
	}
	return 100 * float64(covered) / float64(total)
}

// short trims the module prefix so the per-file table reads as repo paths.
func short(path string) string {
	const module = "github.com/tsic404/kos-taskmanager/"
	if len(path) > len(module) && path[:len(module)] == module {
		return path[len(module):]
	}
	return path
}
