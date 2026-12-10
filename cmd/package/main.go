// Command package builds the kos-taskmanager extension package. It is the
// repository's build entry: the only way an installable artifact is produced.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/tsic404/kos-taskmanager/app"
	"github.com/tsic404/kos-taskmanager/internal/artifact"
)

func main() {
	root := flag.String("root", ".", "repository root holding the asset directory")
	out := flag.String("output", "dist", "directory the artifact is written to")
	flag.Parse()

	if path, digest, err := run(*root, *out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	} else {
		fmt.Printf("%s\n%s\n", path, digest)
	}
}

// run builds the package and writes the artifact and its digest sidecar under
// out. It returns the artifact path and digest rather than exiting, so a test
// can drive the same path the command runs.
func run(root, out string) (string, string, error) {
	pkg, archive, err := artifact.Build(artifact.Options{Root: root})
	if err != nil {
		return "", "", err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return "", "", err
	}

	name := fmt.Sprintf("%s-%s.tar.gz", app.Identifier, app.Version)
	archivePath := filepath.Join(out, name)
	if err := os.WriteFile(archivePath, archive, 0o644); err != nil {
		return "", "", err
	}
	digestPath := archivePath + ".digest"
	if err := os.WriteFile(digestPath, []byte(pkg.Digest+"\n"), 0o644); err != nil {
		return "", "", err
	}
	return archivePath, string(pkg.Digest), nil
}
