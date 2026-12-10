// The build entry writes the installable artifact and its digest sidecar where
// the caller points it, so packaging runs as one command in CI and locally. A
// package missing the entry document it declares would only fail at install
// time, so the build refuses it here (SDK-C-3, SDK-C-4).
package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsic404/kos-taskmanager/app"
)

// repoRoot is the repository root the command builds from: it holds the
// default asset directory `assets`, relative to the command's own directory.
func repoRoot(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "..")
}

func TestPackageRun__WritesTheArtifactAndItsDigestSidecar(t *testing.T) {
	out := t.TempDir()

	path, digest, err := run(repoRoot(t), out)
	if err != nil {
		t.Fatalf("run = %v, want a built package", err)
	}
	want := filepath.Join(out, app.Identifier+"-"+app.Version+".tar.gz")
	if path != want {
		t.Fatalf("artifact path = %q, want %q", path, want)
	}
	archiveBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read the artifact %s: %v", path, err)
	}
	if len(archiveBytes) == 0 {
		t.Fatalf("the artifact %s is empty", path)
	}
	digestBytes, err := os.ReadFile(path + ".digest")
	if err != nil {
		t.Fatalf("read the digest sidecar: %v", err)
	}
	if recorded := strings.TrimSpace(string(digestBytes)); recorded != digest {
		t.Fatalf("digest sidecar = %q, want the returned digest %q", recorded, digest)
	}
	if !strings.HasPrefix(digest, "sha256:") {
		t.Fatalf("digest = %q, want a sha256 digest", digest)
	}
}

func TestPackageRunWithAMissingEntryDocument__FailsWithoutWritingAnything(t *testing.T) {
	out := t.TempDir()
	// Keep every other asset valid and omit only the entry document, so the
	// refusal is the missing entry and not an unreadable asset directory.
	root := t.TempDir()
	assetDir := filepath.Join(root, "assets")
	if err := os.MkdirAll(assetDir, 0o755); err != nil {
		t.Fatalf("create the asset directory: %v", err)
	}
	for _, name := range []string{"app.js", "icon.svg"} {
		if err := os.WriteFile(filepath.Join(assetDir, name), []byte("x"), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	_, _, err := run(root, out)
	if err == nil {
		t.Fatal("a build whose assets omit the declared entry document returned no error, want a failure")
	}
	// The refusal names the missing entry document, so it is the declaration
	// check (requireCarried) that refused, not the asset listing.
	if !strings.Contains(err.Error(), app.DocumentAsset) || !strings.Contains(err.Error(), "does not carry") {
		t.Errorf("err = %q, want a refusal naming the missing %s", err, app.DocumentAsset)
	}
	entries, err := os.ReadDir(out)
	if err != nil {
		t.Fatalf("read the output directory: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("a failed build wrote %d entries, want none", len(entries))
	}
}
