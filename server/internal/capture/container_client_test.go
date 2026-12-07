package capture

import (
	"archive/tar"
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestContainerTarRejectsLinksTraversalOversizeAndExtraFiles(t *testing.T) {
	for _, kind := range []string{"valid", "symlink", "traversal", "large", "extra"} {
		var raw bytes.Buffer
		w := tar.NewWriter(&raw)
		header := &tar.Header{Name: "health.json", Mode: 0600, Size: 2, Typeflag: tar.TypeReg}
		if kind == "symlink" {
			header.Typeflag = tar.TypeSymlink
			header.Linkname = "/etc/passwd"
			header.Size = 0
		}
		if kind == "traversal" {
			header.Name = "../health.json"
		}
		if kind == "large" {
			header.Size = 4097
		}
		w.WriteHeader(header)
		if header.Size > 0 {
			w.Write([]byte(strings.Repeat("x", int(header.Size))))
		}
		if kind == "extra" {
			w.WriteHeader(&tar.Header{Name: "other", Mode: 0600, Size: 0, Typeflag: tar.TypeReg})
		}
		w.Close()
		err := readContainerTar(&raw, "health.json", 4096, io.Discard)
		if (err == nil) != (kind == "valid") {
			t.Fatal("unexpected tar acceptance", kind, err)
		}
	}
}
func TestContainerNamesAndArtifactsAreClosedContracts(t *testing.T) {
	for _, name := range []string{"../secret", "/etc/passwd", "resources/../../private", "native.mitm/secret", "conf/server.key"} {
		if validContainerInput(name) || containerArtifactLimit(name) > 0 {
			t.Fatal("unsafe artifact accepted", name)
		}
	}
	if !validContainerInput("rules.json") || containerArtifactLimit("native.mitm") == 0 {
		t.Fatal("valid contract rejected")
	}
}
