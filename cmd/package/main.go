// Command package builds the kos-taskmanager extension package. It is the
// repository's build entry: the only way an installable artifact is produced.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/tsic404/kos-taskmanager/app"
	"github.com/tsic404/kos-taskmanager/internal/artifact"
)

func main() {
	os.Exit(command(os.Args[1:], os.Stdout, os.Stderr))
}

// command parses one invocation and writes the package. The exit status tells
// the outcomes apart: 0 for a written package or a requested help text, 1 for a
// refused build, and 2 for a malformed invocation.
func command(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("package", flag.ContinueOnError)
	flags.SetOutput(stderr)
	root := flags.String("root", ".", "repository root holding the asset directory")
	out := flags.String("output", "dist", "directory the artifact is written to")
	if err := flags.Parse(args); err != nil {
		// -h and -help ask for the usage text; printing it is not a malformed
		// invocation, so the status stays 0 as the flag package's own CLI does.
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if err := run(*root, *out, stdout); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

// run builds the package and writes the archive with its digest sidecar. The
// package is refused before anything is written when the repository does not
// carry the assets the declaration names (KOSD-C-73).
func run(root, out string, stdout io.Writer) error {
	pkg, archive, err := artifact.Build(artifact.Options{Root: root})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}

	name := fmt.Sprintf("%s-%s.tar.gz", app.Identifier, app.Version)
	archivePath := filepath.Join(out, name)
	if err := os.WriteFile(archivePath, archive, 0o644); err != nil {
		return err
	}
	digestPath := archivePath + ".digest"
	if err := os.WriteFile(digestPath, []byte(pkg.Digest+"\n"), 0o644); err != nil {
		return err
	}

	_, err = fmt.Fprintf(stdout, "%s\n%s\n", archivePath, pkg.Digest)
	return err
}
