// Command version resolves the GitHub Actions build version for the CLI and app.
package main

import (
	"fmt"
	"os"
	"strings"

	"golang.org/x/mod/semver"
)

type build struct {
	version    string
	buildName  string // Windows and Apple platforms require numeric components.
	prerelease bool
}

func resolve(ref, sha string) (build, error) {
	tag, tagged := strings.CutPrefix(ref, "refs/tags/")
	if !tagged {
		return build{version: fmt.Sprintf("dev-%.12s", sha), buildName: "0.0.0"}, nil
	}
	// Canonical expands shorthand tags and strips build metadata. Neither is
	// allowed, so each release has a unique, fully specified version.
	if tag == "" || semver.Canonical(tag) != tag {
		return build{}, fmt.Errorf("invalid release tag %q, expected vX.Y.Z or vX.Y.Z-prerelease", tag)
	}
	pre := semver.Prerelease(tag)
	return build{version: tag, buildName: strings.TrimSuffix(tag[1:], pre), prerelease: pre != ""}, nil
}

func main() {
	b, err := resolve(os.Getenv("GITHUB_REF"), os.Getenv("GITHUB_SHA"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("version=%s\nbuild_name=%s\nprerelease=%t\n", b.version, b.buildName, b.prerelease)
}
