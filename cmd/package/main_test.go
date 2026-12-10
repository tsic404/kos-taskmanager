package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsic404/kos-taskmanager/app"
	"github.com/tsic404/kos-taskmanager/internal/artifact"
)

// writeAssets writes one valid repository tree: every asset the declaration
// names plus a script the page loads.
func writeAssets(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range map[string]string{
		"assets/index.html": "<!doctype html><title>运行视图</title>",
		"assets/icon.svg":   "<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>",
		"assets/app.js":     "export const ready = true;",
	} {
		writeAsset(t, root, name, content)
	}
	return root
}

// writeAsset writes one file under root, creating its directory.
func writeAsset(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

// TestRun__WritesTheArchiveAndItsDigestSidecar pins the build entry: the
// archive is the packed artifact, the sidecar carries its digest, and stdout
// reports both paths.
func TestRun__WritesTheArchiveAndItsDigestSidecar(t *testing.T) {
	root := writeAssets(t)
	out := filepath.Join(t.TempDir(), "dist")
	var stdout bytes.Buffer
	if err := run(root, out, &stdout); err != nil {
		t.Fatalf("run: %v", err)
	}

	pkg, archive, err := artifact.Build(artifact.Options{Root: root})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	archivePath := filepath.Join(out, "kos-taskmanager-"+app.Version+".tar.gz")
	written, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatalf("read archive: %v", err)
	}
	if !bytes.Equal(written, archive) {
		t.Fatalf("archive = %d bytes, want the %d the packer produced", len(written), len(archive))
	}
	digest, err := os.ReadFile(archivePath + ".digest")
	if err != nil {
		t.Fatalf("read digest: %v", err)
	}
	if string(digest) != pkg.Digest.String()+"\n" {
		t.Fatalf("digest = %q, want %q", digest, pkg.Digest.String()+"\n")
	}
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) != 2 || lines[0] != archivePath || lines[1] != pkg.Digest.String() {
		t.Fatalf("stdout = %q, want the archive path and the digest", stdout.String())
	}
}

// TestRun__RefusesAMissingEntryDocumentWithoutWritingOutput pins KOSD-C-73's
// refusal on the real build entry: the repository is valid except for the
// entry document, the reason names that document, and nothing is written.
func TestRun__RefusesAMissingEntryDocumentWithoutWritingOutput(t *testing.T) {
	root := writeAssets(t)
	if err := os.Remove(filepath.Join(root, "assets", "index.html")); err != nil {
		t.Fatalf("remove the entry document: %v", err)
	}
	out := filepath.Join(t.TempDir(), "dist")
	var stdout bytes.Buffer
	err := run(root, out, &stdout)
	if err == nil {
		t.Fatal("run wrote a package whose entry document is missing")
	}
	if !strings.Contains(err.Error(), "does not carry assets/index.html") {
		t.Fatalf("error = %v, want the missing entry document named", err)
	}
	if _, statErr := os.Stat(out); !os.IsNotExist(statErr) {
		t.Fatalf("output %s exists, want no output after a refused package", out)
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q, want nothing reported", stdout.String())
	}
}

// TestRun__RefusesAMissingIcon pins the same refusal for the icon the window
// launcher needs.
func TestRun__RefusesAMissingIcon(t *testing.T) {
	root := writeAssets(t)
	if err := os.Remove(filepath.Join(root, "assets", "icon.svg")); err != nil {
		t.Fatalf("remove the icon: %v", err)
	}
	err := run(root, filepath.Join(t.TempDir(), "dist"), &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "does not carry assets/icon.svg") {
		t.Fatalf("error = %v, want the missing icon named", err)
	}
}

// TestRun__RefusesARootWithoutAssets keeps the listing failure distinct from a
// declaration the repository does not carry.
func TestRun__RefusesARootWithoutAssets(t *testing.T) {
	err := run(t.TempDir(), filepath.Join(t.TempDir(), "dist"), &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "list assets") {
		t.Fatalf("error = %v, want the asset listing to fail", err)
	}
}

// TestRun__ReportsAnOutputDirectoryItCannotCreate pins the write path failure:
// an output path that is already a file is reported instead of being ignored.
func TestRun__ReportsAnOutputDirectoryItCannotCreate(t *testing.T) {
	root := writeAssets(t)
	out := filepath.Join(t.TempDir(), "dist")
	if err := os.WriteFile(out, []byte("not a directory"), 0o644); err != nil {
		t.Fatalf("prepare the output path: %v", err)
	}
	if err := run(root, out, &bytes.Buffer{}); err == nil {
		t.Fatal("run wrote into a path that is a file")
	}
}

// TestCommand__ReturnsZeroAfterWritingThePackage pins the successful CLI path
// with the flags the build target passes.
func TestCommand__ReturnsZeroAfterWritingThePackage(t *testing.T) {
	root := writeAssets(t)
	out := filepath.Join(t.TempDir(), "dist")
	var stdout, stderr bytes.Buffer
	if status := command([]string{"-root", root, "-output", out}, &stdout, &stderr); status != 0 {
		t.Fatalf("status = %d, want zero (stderr: %s)", status, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(out, "kos-taskmanager-"+app.Version+".tar.gz")); err != nil {
		t.Fatalf("archive: %v", err)
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want nothing", stderr.String())
	}
}

// TestCommand__ReturnsOneAndReportsAFailedBuild pins the failed package: the
// reason reaches stderr and the exit status is the build failure's own.
func TestCommand__ReturnsOneAndReportsAFailedBuild(t *testing.T) {
	root := writeAssets(t)
	if err := os.Remove(filepath.Join(root, "assets", "index.html")); err != nil {
		t.Fatalf("remove the entry document: %v", err)
	}
	var stdout, stderr bytes.Buffer
	status := command([]string{"-root", root, "-output", filepath.Join(t.TempDir(), "dist")}, &stdout, &stderr)
	if status != 1 {
		t.Fatalf("status = %d, want 1", status)
	}
	if !strings.Contains(stderr.String(), "does not carry assets/index.html") {
		t.Fatalf("stderr = %q, want the missing entry document named", stderr.String())
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q, want nothing reported", stdout.String())
	}
}

// TestCommand__ReturnsZeroAndPrintsUsageForHelp pins the help path: asking for
// the usage text is a successful invocation, so the status is 0 and the usage
// lands on stderr without building a package.
func TestCommand__ReturnsZeroAndPrintsUsageForHelp(t *testing.T) {
	out := filepath.Join(t.TempDir(), "dist")
	var stdout, stderr bytes.Buffer
	if status := command([]string{"-h", "-output", out}, &stdout, &stderr); status != 0 {
		t.Fatalf("status = %d, want 0 for -h", status)
	}
	if !strings.Contains(stderr.String(), "Usage of package") ||
		!strings.Contains(stderr.String(), "-root") || !strings.Contains(stderr.String(), "-output") {
		t.Fatalf("stderr = %q, want the package usage text", stderr.String())
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q, want nothing reported for help", stdout.String())
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("output %s exists, want no package built for help", out)
	}
}

// TestCommand__ReturnsTwoForAnUnknownFlag keeps a malformed invocation distinct
// from a build the repository refused and from a requested help text.
func TestCommand__ReturnsTwoForAnUnknownFlag(t *testing.T) {
	out := filepath.Join(t.TempDir(), "dist")
	var stdout, stderr bytes.Buffer
	if status := command([]string{"-no-such-flag", "-output", out}, &stdout, &stderr); status != 2 {
		t.Fatalf("status = %d, want 2", status)
	}
	if !strings.Contains(stderr.String(), "flag provided but not defined") {
		t.Fatalf("stderr = %q, want the unknown flag named", stderr.String())
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q, want nothing reported for a malformed invocation", stdout.String())
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("output %s exists, want no package built for a malformed invocation", out)
	}
}

// TestRun__ReportsAnArchiveItCannotWrite pins that a refused write is reported
// instead of printing a package path that does not exist.
func TestRun__ReportsAnArchiveItCannotWrite(t *testing.T) {
	root := writeAssets(t)
	out := filepath.Join(t.TempDir(), "dist")
	if err := os.MkdirAll(out, 0o500); err != nil {
		t.Fatalf("create the read-only output: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(out, 0o755) })
	var stdout bytes.Buffer
	if err := run(root, out, &stdout); err == nil {
		t.Fatal("run reported a package it could not write")
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q, want nothing reported", stdout.String())
	}
}

// TestRun__ReportsADigestSidecarItCannotWrite pins that the archive and its
// digest are reported only as the pair the build writes.
func TestRun__ReportsADigestSidecarItCannotWrite(t *testing.T) {
	root := writeAssets(t)
	out := filepath.Join(t.TempDir(), "dist")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatalf("create the output: %v", err)
	}
	sidecar := filepath.Join(out, "kos-taskmanager-"+app.Version+".tar.gz.digest")
	if err := os.Mkdir(sidecar, 0o755); err != nil {
		t.Fatalf("prepare the digest path: %v", err)
	}
	var stdout bytes.Buffer
	if err := run(root, out, &stdout); err == nil {
		t.Fatal("run reported a package whose digest sidecar it could not write")
	}
}
