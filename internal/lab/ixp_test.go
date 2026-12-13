package lab

import (
	"fmt"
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

// The README has a table of the nodes with their versions, AS numbers and
// addresses. It is written by hand, so this test fails when the model has a
// value that the README does not mention.
func TestREADMEMentionsTheValuesOfTheModel(t *testing.T) {
	readme, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	ixp := IXP()
	mentioned := func(what, value string) {
		t.Helper()
		if !strings.Contains(string(readme), value) {
			t.Errorf("the README does not mention %s %s", what, value)
		}
	}

	for _, image := range []string{ixp.Images.FRR, ixp.Images.GoBGP, ixp.Images.Switch, ixp.Images.Prometheus, ixp.Images.Grafana} {
		_, tag, _ := strings.Cut(image[strings.LastIndex(image, "/")+1:], ":")
		mentioned("the version of "+image, strings.TrimPrefix(tag, "v"))
	}
	for _, r := range ixp.Routers {
		mentioned("the router", "`"+r.Name+"`")
		mentioned("the AS number of "+r.Name, fmt.Sprint(r.ASN))
		mentioned("the router ID of "+r.Name, r.RouterID)
		if r.Prefix != "" {
			mentioned("the prefix of "+r.Name, r.Prefix)
			mentioned("the loopback of "+r.Name, r.Loopback)
		}
	}
	for _, seg := range ixp.Segments {
		mentioned("the subnet of "+seg.Name, seg.Subnet)
		for _, m := range seg.Members {
			mentioned("the address of "+m.Router+" on "+seg.Name, m.Address)
		}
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
