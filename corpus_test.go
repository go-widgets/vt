package vt

import (
	"os"
	"path/filepath"
	"testing"
)

// TestReplayCorpus feeds every raw file under testdata/corpus (and under the
// directories named in VT_CORPUS, a path list: the full ghostty parser and
// stream corpora are 25 MB, kept out of the repository) through a terminal,
// at three sizes and both Write and WriteString. The assertion is the
// contract of Write: it never panics and the model stays inside its bounds.
func TestReplayCorpus(t *testing.T) {
	dirs := []string{filepath.Join("testdata", "corpus")}
	if extra := os.Getenv("VT_CORPUS"); extra != "" {
		dirs = append(dirs, filepath.SplitList(extra)...)
	}
	n := 0
	for _, d := range dirs {
		filepath.WalkDir(d, func(p string, e os.DirEntry, err error) error {
			if err != nil || e.IsDir() || filepath.Base(p) == "NOTICE" {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				t.Errorf("%s: %v", p, err)
				return nil
			}
			n++
			for _, sz := range [][2]int{{80, 24}, {1, 1}, {7, 3}} {
				a, s := New(sz[0], sz[1]), New(sz[0], sz[1])
				a.Write(b)
				s.WriteString(string(b))
				if screen(a) != screen(s) {
					t.Errorf("%s: Write and WriteString differ at %dx%d", p, sz[0], sz[1])
				}
				if a.Cols() != sz[0] || a.Rows() != sz[1] {
					t.Errorf("%s: size became %dx%d", p, a.Cols(), a.Rows())
				}
				if x, y, _ := a.Cursor(); x < 0 || x >= sz[0] || y < 0 || y >= sz[1] {
					t.Errorf("%s: cursor left the screen: %d,%d", p, x, y)
				}
			}
			return nil
		})
	}
	if n == 0 {
		t.Fatal("no corpus file read")
	}
}
