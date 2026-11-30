// Package ripgrep is a source "ripgrep" for goda-cmp.vim that completes the
// words found in the files of the project with ripgrep (rg). It behaves like
// blink-ripgrep.nvim, but rg runs in the plugin process, and only the words
// come back to the editor.
//
// blink-ripgrep.nvim reads the --json output of rg in Lua, on the main
// thread of Neovim. That output carries the whole line of every match, so a
// file made of one long line (a minified JSON, a dump) makes megabytes of it
// for a few words, and the editor stops while they are decoded. This source
// asks rg for the matched words only (--only-matching), reads them as they
// arrive, keeps each word once, and stops rg when enough words are found or
// the request is superseded.
//
// The word before the cursor is a run of ASCII letters, digits, _ and -,
// starting with a letter or a digit. Japanese and Chinese put no space
// between words, and a word boundary of Unicode would take a whole phrase
// as one word, so the boundaries of the search are those of ASCII: the
// candidate from 「Neovimの設定」 is Neovim. A trailing - is not a
// part of a word.
//
// The project is the nearest directory above the file of the buffer that
// has one of RootMarkers (.git by default). Without one, it is the current
// directory of the editor.
package ripgrep

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Shougo/goda-cmp.vim/cmp"
	"github.com/Shougo/goda.vim/sdk"
)

// Params configures the source. The zero value of each field is replaced by
// its default.
type Params struct {
	// Command is the rg executable (default "rg").
	Command string
	// RootMarkers are the names whose directory is the root of the project
	// (default ".git").
	RootMarkers []string
	// IgnoreRoots are the roots not to search, such as the home directory:
	// the source answers nothing when the root of the project is one of
	// them. "~" is expanded.
	IgnoreRoots []string
	// AdditionalPaths are searched as well as the root. "~" is expanded.
	AdditionalPaths []string
	// MinLength is the length of the word before the cursor, in bytes,
	// before which nothing is searched (default 3). The completed lengths
	// of goda-cmp (MinAutoCompleteLength) apply too.
	MinLength int
	// MaxWords stops rg when this many distinct words are found (default
	// 200). The answer is then incomplete, and asked again as more is typed.
	MaxWords int
	// MaxFileSize is --max-filesize of rg (default "1M").
	MaxFileSize string
	// Case is "ignore" (default), "smart" or "sensitive".
	Case string
	// ContextLines is the number of lines shown above and below the match
	// in the preview (default 5).
	ContextLines int
	// ExtraArgs are added to the arguments of rg, before the pattern.
	ExtraArgs []string
}

// Data is the UserData of a candidate: where the word was found first.
type Data struct {
	Path string // absolute
	Line int    // 1-based
	Col  int    // 1-based byte column
}

type source struct {
	p Params
}

// New returns the source "ripgrep".
func New(p Params) cmp.Source {
	if p.Command == "" {
		p.Command = "rg"
	}
	if p.RootMarkers == nil {
		p.RootMarkers = []string{".git"}
	}
	if p.MinLength <= 0 {
		p.MinLength = 3
	}
	if p.MaxWords <= 0 {
		p.MaxWords = 200
	}
	if p.MaxFileSize == "" {
		p.MaxFileSize = "1M"
	}
	if p.Case == "" {
		p.Case = "ignore"
	}
	if p.ContextLines <= 0 {
		p.ContextLines = 5
	}
	p.IgnoreRoots = expandAll(p.IgnoreRoots)
	p.AdditionalPaths = expandAll(p.AdditionalPaths)
	return &source{p: p}
}

func (*source) Name() string { return "ripgrep" }

var wordBefore = regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9_-]*$`)

// prefixStart returns the byte offset in input where the word before the
// cursor starts, or -1 when there is none.
func prefixStart(input string) int {
	loc := wordBefore.FindStringIndex(input)
	if loc == nil {
		return -1
	}
	return loc[0]
}

// CompletePosition is where the ASCII word before the cursor starts.
func (*source) CompletePosition(_ context.Context, _ sdk.Host, c *cmp.Context) int {
	return prefixStart(c.Input)
}

// GatherStream emits the result of Gather once. As a StreamSource, the
// source is not dropped from the completion when rg takes longer than
// hideTimeout (a large project, a cold cache): the words are added to the
// menu when they arrive.
func (s *source) GatherStream(ctx context.Context, h sdk.Host, c *cmp.Context, emit func(cmp.Gathered) error) error {
	g, err := s.Gather(ctx, h, c)
	if err != nil {
		return err
	}
	return emit(g)
}

func (s *source) Gather(ctx context.Context, h sdk.Host, c *cmp.Context) (cmp.Gathered, error) {
	start := prefixStart(c.Input)
	if start < 0 {
		return cmp.Gathered{Start: len(c.Input)}, nil
	}
	g := cmp.Gathered{Start: start}
	prefix := c.Input[start:]
	if len(prefix) < s.p.MinLength {
		// Ask again when the word is long enough.
		g.Incomplete = true
		return g, nil
	}
	root, err := s.root(ctx, h, c.Bufnr)
	if err != nil || root == "" {
		return g, err
	}
	for _, r := range s.p.IgnoreRoots {
		if r == root {
			return g, nil
		}
	}
	words, complete, err := s.search(ctx, prefix, root)
	if err != nil {
		return g, err
	}
	g.Incomplete = !complete
	for _, w := range words {
		g.Items = append(g.Items, cmp.Item{Word: w.text, Kind: "Text", UserData: w.at})
	}
	return g, nil
}

// root returns the root of the project of the buffer.
func (s *source) root(ctx context.Context, h sdk.Host, bufnr int) (string, error) {
	v, err := h.Call(ctx, "expand", "#"+strconv.Itoa(bufnr)+":p:h")
	if err != nil {
		return "", err
	}
	if dir, _ := v.(string); dir != "" {
		if r := findRoot(dir, s.p.RootMarkers); r != "" {
			return r, nil
		}
	}
	v, err = h.Call(ctx, "getcwd")
	if err != nil {
		return "", err
	}
	cwd, _ := v.(string)
	return cwd, nil
}

// findRoot returns the nearest directory from dir upwards that has one of
// markers, or "" when there is none.
func findRoot(dir string, markers []string) string {
	for {
		for _, m := range markers {
			if _, err := os.Stat(filepath.Join(dir, m)); err == nil {
				return dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func expandAll(paths []string) []string {
	home, _ := os.UserHomeDir()
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if home != "" && (p == "~" || strings.HasPrefix(p, "~/")) {
			p = filepath.Join(home, p[1:])
		}
		out = append(out, filepath.Clean(p))
	}
	return out
}

type word struct {
	text string
	at   Data
}

// args returns the arguments of rg searching the words that begin with
// prefix and are longer than it.
func (s *source) args(prefix, root string) []string {
	args := []string{
		"--no-config",
		"--only-matching",
		"--with-filename",
		"--line-number",
		"--column",
		"--no-heading",
		"--null",
		"--color=never",
		"--max-filesize=" + s.p.MaxFileSize,
	}
	switch s.p.Case {
	case "smart":
		args = append(args, "--smart-case")
	case "sensitive":
		args = append(args, "--case-sensitive")
	default:
		args = append(args, "--ignore-case")
	}
	args = append(args, s.p.ExtraArgs...)
	// (?-u:\b) is a word boundary of ASCII. A trailing - is given back by
	// the backtracking, since there is no boundary between - and a space.
	pattern := `(?-u:\b)` + regexp.QuoteMeta(prefix) + `[A-Za-z0-9_-]+(?-u:\b)`
	args = append(args, "--", pattern, root)
	return append(args, s.p.AdditionalPaths...)
}

// search runs rg and returns the distinct words in the order found.
// complete is false when rg was stopped at MaxWords.
func (s *source) search(ctx context.Context, prefix, root string) ([]word, bool, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.p.Command, s.args(prefix, root)...)
	cmd.Dir = root
	cmd.WaitDelay = time.Second
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, false, err
	}
	if err := cmd.Start(); err != nil {
		return nil, false, err
	}

	var words []word
	seen := map[string]bool{}
	complete := true
	sc := bufio.NewScanner(out)
	// Only the matched words are printed, but a path may be long.
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		w, ok := parse(sc.Bytes())
		if !ok || seen[w.text] {
			continue
		}
		seen[w.text] = true
		words = append(words, w)
		if len(words) >= s.p.MaxWords {
			complete = false
			cancel()
			break
		}
	}
	scanErr := sc.Err()
	// Drain what is left, so that rg is not blocked on a full pipe while it
	// is killed.
	_, _ = io.Copy(io.Discard, out)
	waitErr := cmd.Wait()

	if err := ctx.Err(); err != nil && complete {
		// Superseded by the parent context (not stopped at MaxWords).
		return words, false, context.Cause(ctx)
	}
	if scanErr != nil && complete {
		return words, false, scanErr
	}
	var exit *exec.ExitError
	if waitErr != nil && complete && errors.As(waitErr, &exit) {
		// 1 is "no match". 2 is an error of some files (a broken symbolic
		// link, a file it may not read), with the matches of the others.
		if code := exit.ExitCode(); code != 1 && code != 2 {
			return words, false, waitErr
		}
	}
	return words, complete, nil
}

// parse reads a line of rg: path NUL line:column:word.
func parse(b []byte) (word, bool) {
	i := bytes.IndexByte(b, 0)
	if i < 0 {
		return word{}, false
	}
	path, rest := string(b[:i]), b[i+1:]
	j := bytes.IndexByte(rest, ':')
	if j < 0 {
		return word{}, false
	}
	k := bytes.IndexByte(rest[j+1:], ':')
	if k < 0 {
		return word{}, false
	}
	line, err1 := strconv.Atoi(string(rest[:j]))
	col, err2 := strconv.Atoi(string(rest[j+1 : j+1+k]))
	text := string(rest[j+1+k+1:])
	if err1 != nil || err2 != nil || text == "" {
		return word{}, false
	}
	return word{text: text, at: Data{Path: path, Line: line, Col: col}}, true
}

// Preview shows the lines around the place where the word was found first.
func (s *source) Preview(_ context.Context, _ sdk.Host, a cmp.DoneArgs) (cmp.Preview, error) {
	d, ok := a.Item.UserData.(Data)
	if !ok {
		return cmp.Preview{}, nil
	}
	lines, err := around(d.Path, d.Line, s.p.ContextLines)
	if err != nil {
		return cmp.Preview{}, nil
	}
	name := d.Path
	if home, _ := os.UserHomeDir(); home != "" && strings.HasPrefix(name, home+string(filepath.Separator)) {
		name = "~" + name[len(home):]
	}
	lang := strings.TrimPrefix(filepath.Ext(d.Path), ".")
	contents := []string{"`" + name + ":" + strconv.Itoa(d.Line) + "`", "", "```" + lang}
	contents = append(contents, lines...)
	contents = append(contents, "```")
	return cmp.Preview{Kind: cmp.PreviewMarkdown, Contents: contents}, nil
}

// maxPreviewLine cuts a long line of the preview (a minified file).
const maxPreviewLine = 500

// around returns the lines from line-n to line+n of the file.
func around(path string, line, n int) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := bufio.NewReader(f)
	var lines []string
	for i := 1; i <= line+n; i++ {
		l, err := r.ReadString('\n')
		if i >= line-n && (l != "" || err == nil) {
			l = strings.TrimRight(l, "\r\n")
			if len(l) > maxPreviewLine {
				cut := maxPreviewLine
				for cut > 0 && !utf8.RuneStart(l[cut]) {
					cut--
				}
				l = l[:cut] + "…"
			}
			lines = append(lines, l)
		}
		if err != nil {
			break
		}
	}
	return lines, nil
}

var (
	_ cmp.Source             = (*source)(nil)
	_ cmp.StreamSource       = (*source)(nil)
	_ cmp.CompletePositioner = (*source)(nil)
	_ cmp.Previewer          = (*source)(nil)
)
