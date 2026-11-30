package ripgrep

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Shougo/goda-cmp.vim/cmp"
	"github.com/Shougo/goda-cmp.vim/cmp/cmptest"
)

func needRg(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("rg"); err != nil {
		t.Skip("rg is not installed")
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// host answers expand() with dir (the directory of the buffer) and getcwd()
// with cwd.
func host(dir, cwd string) *cmptest.Host {
	return &cmptest.Host{Funcs: map[string]func(...any) (any, error){
		"expand": func(...any) (any, error) { return dir, nil },
		"getcwd": func(...any) (any, error) { return cwd, nil },
	}}
}

func words(g cmp.Gathered) []string {
	var out []string
	for _, it := range g.Items {
		out = append(out, it.Word)
	}
	slices.Sort(out)
	return out
}

func TestPrefixStart(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  int
	}{
		{"Conf", 0},
		{"see Conf", 4},
		{"ほげ、Plan", len("ほげ、")},
		{"foo-ba", 0},
		{"x _foo", 3}, // a word does not start with _
		{"-foo", 1},
		{"ほげ", -1},
		{"", -1},
	} {
		if got := prefixStart(tc.input); got != tc.want {
			t.Errorf("%q: got %d, want %d", tc.input, got, tc.want)
		}
	}
}

func TestParse(t *testing.T) {
	w, ok := parse([]byte("/a/b:c.txt\x0012:7:Neovim"))
	if !ok || w.text != "Neovim" || w.at != (Data{Path: "/a/b:c.txt", Line: 12, Col: 7}) {
		t.Errorf("got %+v %v", w, ok)
	}
	for _, s := range []string{"no-nul", "/a\x00x:1:w", "/a\x001:2:"} {
		if _, ok := parse([]byte(s)); ok {
			t.Errorf("%q: parsed", s)
		}
	}
}

func TestGather(t *testing.T) {
	needRg(t)
	root := t.TempDir()
	write(t, filepath.Join(root, ".git", "HEAD"), "")
	write(t, filepath.Join(root, "docs", "a.md"),
		"Neovimの設定から\nのNeovim-qt- です\nNEOVIM=1 neo x-neo\n")
	// A file of one long line counts its words only.
	write(t, filepath.Join(root, "data.json"),
		`{"k":"`+strings.Repeat("x", 300_000)+` neofetch"}`)
	// Hidden by .gitignore, as rg does.
	write(t, filepath.Join(root, ".gitignore"), "ignored/\n")
	write(t, filepath.Join(root, "ignored", "b.md"), "neonate\n")

	s := New(Params{})
	c := &cmp.Context{Input: "see neo", Bufnr: 1}
	g, err := s.Gather(context.Background(), host(filepath.Join(root, "docs"), "/"), c)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"NEOVIM", "Neovim", "Neovim-qt", "neofetch"}
	if got := words(g); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if g.Start != 4 || g.Incomplete {
		t.Errorf("start %d incomplete %v", g.Start, g.Incomplete)
	}
	for _, it := range g.Items {
		if it.Word == "neofetch" {
			d := it.UserData.(Data)
			if d.Path != filepath.Join(root, "data.json") || d.Line != 1 {
				t.Errorf("data %+v", d)
			}
		}
	}
}

func TestGatherCase(t *testing.T) {
	needRg(t)
	root := t.TempDir()
	write(t, filepath.Join(root, "a.txt"), "Config config\n")
	s := New(Params{Case: "sensitive"})
	g, err := s.Gather(context.Background(), host("", root), &cmp.Context{Input: "conf"})
	if err != nil {
		t.Fatal(err)
	}
	if got := words(g); !slices.Equal(got, []string{"config"}) {
		t.Errorf("got %v", got)
	}
}

func TestGatherMaxWords(t *testing.T) {
	needRg(t)
	root := t.TempDir()
	var b strings.Builder
	for i := range 1000 {
		b.WriteString("prefix" + strings.Repeat("a", i%50) + string(rune('a'+i%26)) + "\n")
	}
	write(t, filepath.Join(root, "a.txt"), b.String())
	s := New(Params{MaxWords: 10})
	g, err := s.Gather(context.Background(), host("", root), &cmp.Context{Input: "pref"})
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Items) != 10 || !g.Incomplete {
		t.Errorf("%d items, incomplete %v", len(g.Items), g.Incomplete)
	}
}

func TestGatherShortAndIgnored(t *testing.T) {
	needRg(t)
	root := t.TempDir()
	write(t, filepath.Join(root, "a.txt"), "config\n")

	g, err := New(Params{}).Gather(context.Background(), host("", root), &cmp.Context{Input: "co"})
	if err != nil || len(g.Items) != 0 || !g.Incomplete {
		t.Errorf("short: %+v %v", g, err)
	}
	g, err = New(Params{IgnoreRoots: []string{root}}).Gather(context.Background(), host("", root), &cmp.Context{Input: "conf"})
	if err != nil || len(g.Items) != 0 {
		t.Errorf("ignored: %+v %v", g, err)
	}
}

func TestGatherCanceled(t *testing.T) {
	needRg(t)
	root := t.TempDir()
	write(t, filepath.Join(root, "a.txt"), "config\n")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := New(Params{}).Gather(ctx, host("", root), &cmp.Context{Input: "conf"}); err == nil {
		t.Error("no error")
	}
}

func TestPreview(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "a.go")
	var lines []string
	for i := 1; i <= 20; i++ {
		lines = append(lines, "line"+string(rune('A'+i-1)))
	}
	write(t, path, strings.Join(lines, "\n")+"\n")
	s := New(Params{ContextLines: 2}).(cmp.Previewer)
	p, err := s.Preview(context.Background(), nil, cmp.DoneArgs{Item: cmp.Item{UserData: Data{Path: path, Line: 10}}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"```go", "lineH", "lineI", "lineJ", "lineK", "lineL", "```"}
	if p.Kind != cmp.PreviewMarkdown || !slices.Equal(p.Contents[2:], want) {
		t.Errorf("got %q", p.Contents)
	}

	// A long line is cut, at a boundary of characters.
	write(t, path, strings.Repeat("あ", 400)+"\n")
	p, _ = s.Preview(context.Background(), nil, cmp.DoneArgs{Item: cmp.Item{UserData: Data{Path: path, Line: 1}}})
	if l := p.Contents[3]; !strings.HasSuffix(l, "あ…") || len(l) > maxPreviewLine+len("…") {
		t.Errorf("got %d bytes", len(l))
	}
}
