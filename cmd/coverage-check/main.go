// Command coverage-check gates this repository's production coverage. It reads
// the raw Go cover profile and the Node LCOV report instead of a rounded
// percentage, so a figure just below the threshold cannot pass by display
// rounding, and it fails when a shipped JavaScript asset was never loaded by
// the test run, so an unexercised asset cannot escape the denominator.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// count is one file's exact numerator and denominator.
type count struct {
	covered int
	total   int
}

// add accumulates another measurement.
func (c *count) add(other count) {
	c.covered += other.covered
	c.total += other.total
}

// goBlocks keys the raw profile blocks so a block repeated by a multi-package
// profile is measured once.
type goBlocks map[string]map[string]int

func main() {
	goProfile := flag.String("go-profile", "", "raw Go cover profile the unit run wrote")
	goMin := flag.Float64("go-min", 0, "minimum Go coverage percentage; 0 skips the gate")
	jsLCOV := flag.String("js-lcov", "", "LCOV report the Node coverage run wrote")
	jsAssets := flag.String("js-assets", "", "directory holding the shipped JavaScript assets")
	jsMin := flag.Float64("js-min", 0, "minimum JavaScript coverage percentage; 0 skips the gate")
	flag.Parse()

	if *goProfile != "" {
		files, total, err := goCoverage(*goProfile)
		if err != nil {
			fmt.Fprintln(os.Stderr, "coverage-check:", err)
			os.Exit(1)
		}
		report("Go", files, total)
		if err := gate("Go", total, *goMin); err != nil {
			fmt.Fprintln(os.Stderr, "coverage-check:", err)
			os.Exit(2)
		}
	}
	if *jsLCOV != "" || *jsAssets != "" {
		if *jsLCOV == "" || *jsAssets == "" {
			fmt.Fprintln(os.Stderr, "coverage-check: -js-lcov and -js-assets are required together")
			os.Exit(1)
		}
		files, total, err := jsCoverage(*jsLCOV, *jsAssets)
		if err != nil {
			fmt.Fprintln(os.Stderr, "coverage-check:", err)
			os.Exit(1)
		}
		report("JavaScript", files, total)
		if err := gate("JavaScript", total, *jsMin); err != nil {
			fmt.Fprintln(os.Stderr, "coverage-check:", err)
			os.Exit(2)
		}
	}
}

// report prints each file's numerator and denominator, then the total, so the
// figure is reproducible from the raw reports rather than a bare number.
func report(language string, files map[string]count, total count) {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		file := files[name]
		fmt.Printf("%s %s %d/%d\n", language, name, file.covered, file.total)
	}
	fmt.Printf("%s total %d/%d = %.4f%%\n", language, total.covered, total.total, percent(total))
}

// percent is the exact ratio as a percentage; it is used for display and for
// the gate, never a rounded value read back from a tool's report.
func percent(c count) float64 {
	if c.total == 0 {
		return 0
	}
	return float64(c.covered) / float64(c.total) * 100
}

// gate compares the exact ratio with the minimum. A threshold of zero skips
// the comparison; a report without measurements always fails.
func gate(language string, total count, minimum float64) error {
	if total.total == 0 {
		return fmt.Errorf("%s coverage has no measured lines", language)
	}
	if minimum > 0 && percent(total) < minimum {
		return fmt.Errorf("%s coverage %.4f%% (%d/%d) is below the %.0f%% threshold",
			language, percent(total), total.covered, total.total, minimum)
	}
	fmt.Printf("coverage-check: %s coverage %.4f%% (%d/%d) meets the %.0f%% threshold\n",
		language, percent(total), total.covered, total.total, minimum)
	return nil
}

// goCoverage reads the raw Go profile: every block's statement count and the
// hit count the unit run recorded. Blocks repeated by the profile are merged by
// their file, start and end so one measurement is counted once.
func goCoverage(profile string) (map[string]count, count, error) {
	file, err := os.Open(profile)
	if err != nil {
		return nil, count{}, fmt.Errorf("open the Go profile: %w", err)
	}
	defer file.Close()

	blocks := make(goBlocks)
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "mode:") {
			continue
		}
		location, statements, hits, err := parseGoBlock(line)
		if err != nil {
			return nil, count{}, err
		}
		fileBlocks, known := blocks[location.file]
		if !known {
			fileBlocks = map[string]int{}
			blocks[location.file] = fileBlocks
		}
		key := location.span
		if hits > fileBlocks[key] {
			fileBlocks[key] = hits
		}
		// One file is instrumented once per test binary, and the builds can
		// split the same span differently; the larger statement count is the
		// block's own, so a duplicate cannot shrink the denominator.
		if statements > fileBlocks[key+"#statements"] {
			fileBlocks[key+"#statements"] = statements
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, count{}, fmt.Errorf("read the Go profile: %w", err)
	}

	files := make(map[string]count, len(blocks))
	var total count
	for name, fileBlocks := range blocks {
		var fileCount count
		for key, statements := range fileBlocks {
			if !strings.HasSuffix(key, "#statements") {
				continue
			}
			fileCount.total += statements
			if fileBlocks[strings.TrimSuffix(key, "#statements")] > 0 {
				fileCount.covered += statements
			}
		}
		files[filepath.ToSlash(name)] = fileCount
		total.add(fileCount)
	}
	if total.total == 0 {
		return nil, count{}, fmt.Errorf("the Go profile %s has no measured blocks", profile)
	}
	return files, total, nil
}

// blockLocation is one profile block's file and its whole span. The span is
// the key because two builds of one file can split the same start into
// different blocks; keying on the start alone would merge them and lose
// statements.
type blockLocation struct {
	file string
	span string
}

// parseGoBlock reads one raw profile line:
// path:startLine.startCol,endLine.endCol statements hits.
func parseGoBlock(line string) (blockLocation, int, int, error) {
	colon := strings.LastIndex(line, ":")
	if colon < 0 {
		return blockLocation{}, 0, 0, fmt.Errorf("Go profile line %q has no file separator", line)
	}
	fileName := line[:colon]
	fields := strings.Fields(line[colon+1:])
	if len(fields) != 3 {
		return blockLocation{}, 0, 0, fmt.Errorf("Go profile line %q does not carry a block", line)
	}
	statements, err := strconv.Atoi(fields[1])
	if err != nil {
		return blockLocation{}, 0, 0, fmt.Errorf("Go profile line %q has invalid statements: %w", line, err)
	}
	hits, err := strconv.Atoi(fields[2])
	if err != nil {
		return blockLocation{}, 0, 0, fmt.Errorf("Go profile line %q has invalid hits: %w", line, err)
	}
	return blockLocation{file: fileName, span: fields[0]}, statements, hits, nil
}

// jsCoverage reads the LCOV report and measures every shipped JavaScript asset
// under assets. An asset the report never mentions was not loaded by any test,
// so its lines are zero rows in the denominator and the gate fails instead of
// silently omitting it.
func jsCoverage(reportPath, assetsDir string) (map[string]count, count, error) {
	measured, err := readLCOV(reportPath)
	if err != nil {
		return nil, count{}, err
	}
	assets, err := shippedAssets(assetsDir)
	if err != nil {
		return nil, count{}, err
	}
	files := make(map[string]count, len(assets))
	var total count
	var unloaded []string
	for _, asset := range assets {
		fileCount, measuredNow := measured[asset]
		if !measuredNow {
			unloaded = append(unloaded, asset)
			continue
		}
		key, err := filepath.Rel(mustAbs("."), asset)
		if err != nil {
			return nil, count{}, fmt.Errorf("name the asset %s: %w", asset, err)
		}
		files[key] = fileCount
		total.add(fileCount)
	}
	if len(unloaded) > 0 {
		sort.Strings(unloaded)
		return nil, count{}, fmt.Errorf("shipped assets were never loaded by the test run: %s",
			strings.Join(unloaded, ", "))
	}
	if len(assets) == 0 {
		return nil, count{}, fmt.Errorf("no shipped JavaScript assets under %s", assetsDir)
	}
	return files, total, nil
}

// shippedAssets walks the asset directory recursively, which is the same set
// the packer puts into the artifact. Only JavaScript files carry executable
// lines; the document, styles and icon are not measured as code.
func shippedAssets(dir string) ([]string, error) {
	var assets []string
	err := filepath.WalkDir(dir, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(name, ".js") {
			return nil
		}
		assets = append(assets, mustAbs(name))
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk the shipped assets: %w", err)
	}
	sort.Strings(assets)
	return assets, nil
}

// readLCOV turns the LCOV records into one covered/total count per absolute
// file path. A record appears once per file; repeating sections are merged.
func readLCOV(reportPath string) (map[string]count, error) {
	file, err := os.Open(reportPath)
	if err != nil {
		return nil, fmt.Errorf("open the LCOV report: %w", err)
	}
	defer file.Close()

	measured := make(map[string]count)
	current := ""
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		switch {
		case strings.HasPrefix(line, "SF:"):
			current = mustAbs(strings.TrimPrefix(line, "SF:"))
		case strings.HasPrefix(line, "DA:") && current != "":
			fields := strings.Split(strings.TrimPrefix(line, "DA:"), ",")
			if len(fields) < 2 {
				continue
			}
			hits, err := strconv.Atoi(strings.TrimSpace(fields[1]))
			if err != nil {
				return nil, fmt.Errorf("LCOV line %q has invalid hits: %w", line, err)
			}
			fileCount := measured[current]
			fileCount.total++
			if hits > 0 {
				fileCount.covered++
			}
			measured[current] = fileCount
		case line == "end_of_record":
			current = ""
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read the LCOV report: %w", err)
	}
	if len(measured) == 0 {
		return nil, fmt.Errorf("the LCOV report %s has no file records", reportPath)
	}
	return measured, nil
}

// mustAbs resolves one path against the working directory, which is the
// directory both the Node run and this check start from.
func mustAbs(name string) string {
	absolute, err := filepath.Abs(name)
	if err != nil {
		return filepath.Clean(name)
	}
	return absolute
}
