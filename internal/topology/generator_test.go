package topology

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/Rodrick01/06-ixp-bgp-peering/internal/lab"
)

// repoRoot is the repository root seen from this package.
var repoRoot = filepath.Join("..", "..")

// The generated files are committed, so that the lab can be read and deployed
// without running the generator. They are the golden files of this test: it
// fails when one of them is not what the generator renders from the model.
func TestCommittedFilesMatchTheModel(t *testing.T) {
	files, err := Files(lab.IXP())
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range sortedPaths(files) {
		got, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(path)))
		if err != nil {
			t.Errorf("%s is not in the repository: %v\nrun: go run ./cmd/orchestrator", path, err)
			continue
		}
		if !bytes.Equal(got, files[path]) {
			t.Errorf("%s is not what the generator renders.\n%s\nrun: go run ./cmd/orchestrator",
				path, firstDifference(got, files[path]))
		}
	}
}

// A router that leaves the model must not leave its configuration behind,
// because "make check-configs" picks the files up by their names.
func TestNoConfigurationIsLeftOver(t *testing.T) {
	files, err := Files(lab.IXP())
	if err != nil {
		t.Fatal(err)
	}
	for _, pattern := range []string{"configs/*/gobgpd.toml", "configs/*/frr.conf"} {
		found, err := filepath.Glob(filepath.Join(repoRoot, filepath.FromSlash(pattern)))
		if err != nil {
			t.Fatal(err)
		}
		for _, full := range found {
			rel, err := filepath.Rel(repoRoot, full)
			if err != nil {
				t.Fatal(err)
			}
			if path := filepath.ToSlash(rel); files[path] == nil {
				t.Errorf("%s is in the repository but the generator does not render it", path)
			}
		}
	}
}

func TestFilesListsOneConfigurationPerRouter(t *testing.T) {
	files, err := Files(lab.IXP())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"configs/g2/gobgpd.toml",
		"configs/prometheus/prometheus.yml",
		"configs/r1/frr.conf",
		"configs/r3/frr.conf",
		"configs/r4/frr.conf",
		"configs/rs/gobgpd.toml",
		"ixp-lab.clab.yml",
		"lab.mk",
	}
	if got := sortedPaths(files); !slices.Equal(got, want) {
		t.Errorf("Files() rendered\n%v\nwant\n%v", got, want)
	}
	for path, content := range files {
		firstLine, _, _ := strings.Cut(string(content), "\n")
		if !strings.Contains(firstLine, header) {
			t.Errorf("%s does not start with the generated-file notice: %q", path, firstLine)
		}
		if !bytes.HasSuffix(content, []byte("\n")) || bytes.Contains(content, []byte("\r")) {
			t.Errorf("%s must end with a newline and have no carriage returns", path)
		}
	}
}

func TestFilesRejectsAnInvalidLab(t *testing.T) {
	broken := lab.IXP()
	broken.Sessions[0].Segment = "nowhere"
	_, err := Files(broken)
	if err == nil || !strings.Contains(err.Error(), `unknown segment "nowhere"`) {
		t.Errorf("Files() error = %v, want it to name the unknown segment", err)
	}
}

func TestWritePutsTheFilesUnderTheDirectory(t *testing.T) {
	dir := t.TempDir()
	paths, err := Write(dir, lab.IXP())
	if err != nil {
		t.Fatal(err)
	}
	files, err := Files(lab.IXP())
	if err != nil {
		t.Fatal(err)
	}
	if want := sortedPaths(files); !slices.Equal(paths, want) {
		t.Errorf("Write() returned %v, want %v", paths, want)
	}
	for _, path := range paths {
		got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(path)))
		if err != nil {
			t.Errorf("%s was not written: %v", path, err)
		} else if !bytes.Equal(got, files[path]) {
			t.Errorf("%s was written with other content than Files() renders", path)
		}
	}
}

func sortedPaths(files map[string][]byte) []string {
	paths := make([]string, 0, len(files))
	for path := range files {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}

// firstDifference describes the first line where two files differ.
func firstDifference(got, want []byte) string {
	gotLines := strings.Split(string(got), "\n")
	wantLines := strings.Split(string(want), "\n")
	for i := 0; i < len(gotLines) || i < len(wantLines); i++ {
		var g, w string
		if i < len(gotLines) {
			g = gotLines[i]
		}
		if i < len(wantLines) {
			w = wantLines[i]
		}
		if g != w {
			return fmt.Sprintf("line %d\n  repository: %q\n  generator:  %q", i+1, g, w)
		}
	}
	return "the files are equal"
}
