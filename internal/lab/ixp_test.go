package lab

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestIXPIsValid(t *testing.T) {
	if err := IXP().Validate(); err != nil {
		t.Fatalf("the lab is not valid:\n%v", err)
	}
}

// The GoBGP image is built from images/gobgp. The model only carries the
// release number in the image tag, so the Dockerfile and its checksum file
// must name the same release.
func TestGoBGPReleaseMatchesTheImageBuild(t *testing.T) {
	dir := filepath.Join("..", "..", "images", "gobgp")

	dockerfile, err := os.ReadFile(filepath.Join(dir, "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "ARG GOBGP_VERSION=" + gobgpVersion + "\n"; !strings.Contains(string(dockerfile), want) {
		t.Errorf("the Dockerfile does not contain %q", strings.TrimSpace(want))
	}

	sums, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"amd64", "arm64"} {
		line := regexp.MustCompile(`(?m)^[0-9a-f]{64}  gobgp_` + regexp.QuoteMeta(gobgpVersion) + `_linux_` + arch + `\.tar\.gz$`)
		if !line.Match(sums) {
			t.Errorf("SHA256SUMS has no checksum for release %s on %s", gobgpVersion, arch)
		}
	}
}
