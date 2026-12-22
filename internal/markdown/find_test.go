package markdown

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// found runs Find and returns the paths, sorted.
func found(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	if err := Find(context.Background(), dir, func(fs []File) {
		for _, f := range fs {
			out = append(out, f.Path)
		}
	}); err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

func TestFind(t *testing.T) {
	files := map[string]string{
		"a.md": "hola", "b.MD": "", "sub/muy/c.markdown": "", "d.txt": "", "md": "", "carpeta.md/e.md": "",
		"fuera/x.md": "",
	}
	for _, skipped := range []string{".git", ".oculta", "node_modules", "vendor", "dist", "build", "target", "__pycache__"} {
		files["sub/"+skipped+"/no.md"] = ""
	}
	dir := tree(t, files)
	want := []string{"a.md", "b.MD", "carpeta.md/e.md", "fuera/x.md", "sub/muy/c.markdown"}
	if runtime.GOOS != "windows" {
		for link, target := range map[string]string{"enlace": "fuera", "enlace.md": "a.md", "roto.md": "nada"} {
			if err := os.Symlink(filepath.Join(dir, target), filepath.Join(dir, link)); err != nil {
				t.Fatal(err)
			}
		}
		// A link to a document counts; one to a folder could go in circles.
		want = append(want, "enlace.md")
		if err := os.Mkdir(filepath.Join(dir, "cerrada"), 0o000); err != nil {
			t.Fatal(err)
		}
	}
	slices.Sort(want)
	if got := found(t, dir); !slices.Equal(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
	if runtime.GOOS != "windows" {
		if got := found(t, filepath.Join(dir, "enlace")); !slices.Equal(got, []string{"x.md"}) {
			t.Errorf("a link chosen by the user should be searched: %v", got)
		}
	}
	// The user may choose a folder that would be skipped inside another.
	if got := found(t, filepath.Join(dir, "sub", ".oculta")); !slices.Equal(got, []string{"no.md"}) {
		t.Errorf("got %v", got)
	}
	if err := Find(context.Background(), filepath.Join(dir, "nada"), func([]File) {}); err == nil {
		t.Error("a missing folder should fail")
	}
}

func TestFind_SizeAndDate(t *testing.T) {
	dir := tree(t, map[string]string{"a.md": "hola"})
	_ = Find(context.Background(), dir, func(fs []File) {
		if len(fs) != 1 || fs[0].Size != 4 || time.Since(fs[0].ModTime) > time.Minute {
			t.Errorf("got %+v", fs)
		}
	})
}

func TestFind_Batches(t *testing.T) {
	files := map[string]string{}
	for i := range 450 {
		files[fmt.Sprintf("%03d.md", i)] = ""
	}
	dir := tree(t, files)
	total, batches := 0, 0
	if err := Find(context.Background(), dir, func(fs []File) { batches++; total += len(fs) }); err != nil || total != 450 || batches < 3 {
		t.Errorf("%d files in %d batches, %v", total, batches, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	batches = 0
	if err := Find(ctx, dir, func([]File) { batches++; cancel() }); !errors.Is(err, context.Canceled) || batches != 1 {
		t.Errorf("after cancelling: %d batches, %v", batches, err)
	}
}

func TestSortRecent(t *testing.T) {
	now := time.Now()
	fs := []File{{Path: "b", ModTime: now}, {Path: "viejo", ModTime: now.Add(-time.Hour)}, {Path: "a", ModTime: now}}
	SortRecent(fs)
	if fs[0].Path != "a" || fs[1].Path != "b" || fs[2].Path != "viejo" {
		t.Errorf("got %v", fs)
	}
}

func TestRecent(t *testing.T) {
	r := Recent{Path: filepath.Join(t.TempDir(), "devutils", "markdown.json")}
	if got := r.Load(); len(got) != 0 {
		t.Errorf("without a file: %v", got)
	}
	for i := range 11 {
		if err := r.Add(fmt.Sprintf("/c%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(r.Load(), " "); got != "/c10 /c9 /c8 /c7 /c6 /c5 /c4 /c3 /c2 /c1" {
		t.Errorf("got %s", got)
	}
	if err := r.Add("/c5"); err != nil {
		t.Fatal(err)
	}
	if got := r.Load(); len(got) != 10 || got[0] != "/c5" || got[1] != "/c10" {
		t.Errorf("a repeated folder should move to the top: %v", got)
	}
	if err := os.WriteFile(r.Path, []byte("{roto"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := r.Load(); len(got) != 0 {
		t.Errorf("a damaged file: %v", got)
	}
	if err := r.Add("/x"); err != nil || len(r.Load()) != 1 {
		t.Errorf("it should recover: %v", err)
	}
}

func TestStartDir(t *testing.T) {
	dir := tree(t, map[string]string{"home/": "", "home/proyecto/": "", "home/otro/": ""})
	at := func(p string) string { return filepath.Join(dir, p) }
	for name, tc := range map[string]struct {
		cwd    string
		recent []string
		want   string
	}{
		"in a project":     {at("home/proyecto"), []string{at("home/otro")}, at("home/proyecto")},
		"at home":          {at("home"), []string{at("home/borrada"), at("home/otro"), at("home/proyecto")}, at("home/otro")},
		"at home, nothing": {at("home"), nil, at("home")},
	} {
		if got := StartDir(tc.cwd, at("home"), tc.recent); got != tc.want {
			t.Errorf("%s: got %s, want %s", name, got, tc.want)
		}
	}
}
