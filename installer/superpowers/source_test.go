package superpowers

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func archive(t *testing.T, name string, kind byte) []byte {
	t.Helper()
	var b bytes.Buffer
	g := gzip.NewWriter(&b)
	w := tar.NewWriter(g)
	h := &tar.Header{Name: "root/" + name, Typeflag: kind, Mode: 0600}
	if kind == tar.TypeReg {
		h.Size = 2
	}
	if kind == tar.TypeSymlink {
		h.Linkname = "/etc/passwd"
	}
	if err := w.WriteHeader(h); err != nil {
		t.Fatal(err)
	}
	if kind == tar.TypeReg {
		w.Write([]byte("ok"))
	}
	w.Close()
	g.Close()
	return b.Bytes()
}
func TestArchiveRejectsTraversalAndLinks(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind byte
	}{{"../escape", tar.TypeReg}, {"link", tar.TypeSymlink}, {"/absolute", tar.TypeReg}} {
		dir := t.TempDir()
		if err := extractArchive(bytes.NewReader(archive(t, tc.name, tc.kind)), dir, "root"); err == nil {
			t.Fatal("unsafe archive accepted", tc.name)
		}
	}
}
func TestArchiveExtractsRegularFile(t *testing.T) {
	dir := t.TempDir()
	if err := extractArchive(bytes.NewReader(archive(t, "skills/test.md", tar.TypeReg)), dir, "root"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "skills/test.md"))
	if err != nil || string(b) != "ok" {
		t.Fatal(err)
	}
}
func TestManagedSourceRejectsEdits(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "skill.md"), []byte("original"), 0600)
	if err := saveManifest(dir); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "skill.md"), []byte("edited"), 0600)
	if verifySource(dir) == nil {
		t.Fatal("source edit ignored")
	}
}
func TestPinnedSourceInstall(t *testing.T) {
	p := os.Getenv("CAMP_TEST_SUPERPOWERS_ARCHIVE")
	if p == "" {
		t.Skip("pinned archive fixture required")
	}
	t.Setenv("CAMP_CLIENT_CONFIG_DIR", t.TempDir())
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	dir, err := prepareSource(context.Background(), f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "scripts/workspace-provider")); err != nil {
		t.Fatal(err)
	}
	if verifySource(dir) != nil {
		t.Fatal("source did not verify")
	}
}
