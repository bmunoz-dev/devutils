//go:build !windows

package markdown

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// A new page follows the umask, like any file that the user creates.
func TestWriteFile_Umask(t *testing.T) {
	dir := tree(t, map[string]string{"vieja.html": "x"})
	old := syscall.Umask(0o077)
	defer syscall.Umask(old)
	for name, want := range map[string]os.FileMode{"nueva.html": 0o600, "vieja.html": 0o644} {
		path := filepath.Join(dir, name)
		if err := WriteFile(path, []byte("x")); err != nil {
			t.Fatal(err)
		}
		if info, _ := os.Stat(path); info.Mode().Perm() != want {
			t.Errorf("%s has permissions %v, want %v", name, info.Mode().Perm(), want)
		}
	}
}

// The first export to a link creates the file it leads to.
func TestWriteFile_LinkToNothing(t *testing.T) {
	dir := tree(t, map[string]string{"real/": "", "enlaces/": ""})
	real := filepath.Join(dir, "real/x.html")
	for name, target := range map[string]string{"a.html": real, "b.html": "../real/x.html", "c.html": "b.html"} {
		link := filepath.Join(dir, "enlaces", name)
		_ = os.Remove(real)
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		if name == "c.html" { // a link to another link
			if _, err := os.Lstat(filepath.Join(dir, "enlaces/b.html")); err != nil {
				_ = os.Symlink("../real/x.html", filepath.Join(dir, "enlaces/b.html"))
			}
		}
		if err := WriteFile(link, []byte(name)); err != nil {
			t.Fatal(err)
		}
		if data, _ := os.ReadFile(real); string(data) != name {
			t.Errorf("%s: the page has %q", name, data)
		}
		if got, err := os.Readlink(link); err != nil || got != target {
			t.Errorf("%s is no longer a link: %v", name, err)
		}
		_ = os.Remove(filepath.Join(dir, "enlaces/b.html"))
	}
	loop := filepath.Join(dir, "enlaces/vuelta.html")
	if err := os.Symlink("vuelta.html", loop); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(loop, nil); err == nil {
		t.Error("a link to itself should fail")
	}
}
