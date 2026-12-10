package artifact

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsic404/kos-sdk/packaging"

	"github.com/tsic404/kos-taskmanager/app"
)

// assetRoot writes a repository tree holding the assets a case names.
func assetRoot(t *testing.T, entries map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range entries {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("create %s: %v", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	return root
}

// carriedAssets is a valid repository asset set: the declaration's entry and
// icon plus one script.
func carriedAssets() map[string]string {
	return map[string]string{
		app.DocumentAsset: "<!doctype html>",
		app.IconAsset:     "<svg></svg>",
		"assets/app.js":   "export const ready = true;",
	}
}

// TestAssetPaths__ReturnsEveryShippedAssetSorted pins the archive entry set:
// every file under the asset directory, in one stable order.
func TestAssetPaths__ReturnsEveryShippedAssetSorted(t *testing.T) {
	root := assetRoot(t, map[string]string{
		"assets/z.js":       "",
		"assets/a/a.js":     "",
		"assets/index.html": "",
	})
	names, err := AssetPaths(Options{Root: root})
	if err != nil {
		t.Fatalf("asset paths: %v", err)
	}
	want := []string{"assets/a/a.js", "assets/index.html", "assets/z.js"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("names = %v, want %v", names, want)
	}
}

// TestAssetPaths__UsesTheConfiguredAssetDirectory pins the option that lets a
// case point at another directory without changing the declared entry path.
func TestAssetPaths__UsesTheConfiguredAssetDirectory(t *testing.T) {
	root := assetRoot(t, map[string]string{"ui/index.html": ""})
	names, err := AssetPaths(Options{Root: root, AssetsDir: "ui"})
	if err != nil {
		t.Fatalf("asset paths: %v", err)
	}
	if len(names) != 1 || names[0] != "ui/index.html" {
		t.Fatalf("names = %v, want the configured directory's asset", names)
	}
}

// TestAssetPaths__FailsWhenTheAssetDirectoryIsMissing pins that a missing
// directory is a listing failure, not an empty package.
func TestAssetPaths__FailsWhenTheAssetDirectoryIsMissing(t *testing.T) {
	if _, err := AssetPaths(Options{Root: t.TempDir()}); err == nil ||
		!strings.Contains(err.Error(), "list assets") {
		t.Fatalf("error = %v, want a listing failure", err)
	}
}

// TestAssets__CarriesEveryAssetContent pins that the packed bytes are the
// repository's own.
func TestAssets__CarriesEveryAssetContent(t *testing.T) {
	root := assetRoot(t, map[string]string{"assets/index.html": "<!doctype html>"})
	assets, err := Assets(Options{Root: root})
	if err != nil {
		t.Fatalf("assets: %v", err)
	}
	if len(assets) != 1 || assets[0].Path != "assets/index.html" ||
		string(assets[0].Content) != "<!doctype html>" {
		t.Fatalf("assets = %+v, want the carried content", assets)
	}
}

// TestBuild__PacksTheDeclarationWithTheRepositoryAssets pins SDK-C-3 and
// SDK-C-4: the artifact is accepted by the same verification an install path
// runs, and its digest is the one the sidecar names.
func TestBuild__PacksTheDeclarationWithTheRepositoryAssets(t *testing.T) {
	root := assetRoot(t, carriedAssets())
	pkg, archive, err := Build(Options{Root: root})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if pkg.Digest == "" || len(archive) == 0 {
		t.Fatalf("package = %+v, archive = %d bytes, want a packed artifact", pkg, len(archive))
	}
	verified, err := packaging.Verify(archive, pkg.Digest)
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if verified.Digest != pkg.Digest {
		t.Fatalf("verified digest = %q, want %q", verified.Digest, pkg.Digest)
	}
}

// TestBuild__RefusesAMissingEntryDocument pins KOSD-C-73: a package whose
// entry names an asset it does not carry is refused.
func TestBuild__RefusesAMissingEntryDocument(t *testing.T) {
	root := assetRoot(t, map[string]string{app.IconAsset: "<svg></svg>"})
	if _, _, err := Build(Options{Root: root}); err == nil ||
		!strings.Contains(err.Error(), "does not carry "+app.DocumentAsset) {
		t.Fatalf("error = %v, want the missing entry document named", err)
	}
}

// TestBuild__RefusesAMissingIcon pins the same refusal for the launcher icon.
func TestBuild__RefusesAMissingIcon(t *testing.T) {
	root := assetRoot(t, map[string]string{app.DocumentAsset: "<!doctype html>"})
	if _, _, err := Build(Options{Root: root}); err == nil ||
		!strings.Contains(err.Error(), "does not carry "+app.IconAsset) {
		t.Fatalf("error = %v, want the missing icon named", err)
	}
}

// TestBuild__RefusesAnUnreadableAsset pins that a carried path the build cannot
// read fails before packing instead of producing a partial package.
func TestBuild__RefusesAnUnreadableAsset(t *testing.T) {
	root := assetRoot(t, map[string]string{app.IconAsset: "<svg></svg>"})
	if err := os.MkdirAll(filepath.Join(root, "assets"), 0o755); err != nil {
		t.Fatalf("create assets: %v", err)
	}
	if err := os.Symlink(filepath.Join(root, "missing-target"),
		filepath.Join(root, "assets", "index.html")); err != nil {
		t.Fatalf("link the entry document: %v", err)
	}
	if _, _, err := Build(Options{Root: root}); err == nil ||
		!strings.Contains(err.Error(), "read asset") {
		t.Fatalf("error = %v, want the unreadable asset named", err)
	}
}

// TestBuildFiles__PacksExactlyTheGivenAssets pins the case helper: the digest
// covers the given set and nothing the repository happens to carry.
func TestBuildFiles__PacksExactlyTheGivenAssets(t *testing.T) {
	pkg, archive, err := BuildFiles([]packaging.Asset{
		{Path: app.DocumentAsset, Content: []byte("<!doctype html>")},
		{Path: app.IconAsset, Content: []byte("<svg></svg>")},
	})
	if err != nil {
		t.Fatalf("build files: %v", err)
	}
	if pkg.Digest == "" || len(archive) == 0 {
		t.Fatalf("package = %+v, archive = %d bytes, want a packed artifact", pkg, len(archive))
	}
}

// TestDeclarationDocument__EncodesTheDeclaredExtension pins that the packer
// receives the same declaration the reader and the shell read.
func TestDeclarationDocument__EncodesTheDeclaredExtension(t *testing.T) {
	document, err := declarationDocument()
	if err != nil {
		t.Fatalf("declaration document: %v", err)
	}
	fields, ok := document.(map[string]any)
	if !ok {
		t.Fatalf("document = %T, want the manifest object", document)
	}
	if fields["identifier"] != app.Identifier || fields["version"] != app.Version {
		t.Fatalf("document = %v, want this package's identity", fields)
	}
}
