package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/bluekeyes/go-gitdiff/gitdiff"
)

type Kind byte

const (
	Context Kind = iota
	Added
	Deleted
	Hunk
	Note
	Title // a turn's prompt
	File  // starts a file in a whole turn's diff
)

type Span struct {
	Type chroma.TokenType
	Text string
}

type Line struct {
	Kind  Kind
	Num   int // line number shown in the gutter, 0 for none
	Old   int // for context lines in a diff, the number before the change
	At    int // line in the working file, for the editor
	Text  string
	Spans []Span
	Path  string // the file, where one preview holds several
}

// Doc is what the preview pane shows: a diff or a file.
type Doc struct {
	Lines []Line
	Image image.Image // drawn below the lines
	// Partial is that some lines have yet to be highlighted.
	Partial bool
}

func note(s string) Doc { return Doc{Lines: []Line{{Kind: Note, Text: s, At: 1}}} }

// clean expands tabs and drops control characters, so file contents can't
// send escape sequences to the terminal.
func clean(s string) string {
	s = strings.TrimRight(s, "\r\n")
	s = strings.ReplaceAll(s, "\t", "    ")
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

func readText(path string) ([]string, string) {
	st, err := os.Lstat(path)
	switch {
	case err != nil:
		return nil, "file does not exist"
	case !st.Mode().IsRegular():
		return nil, "not a regular file"
	case st.Size() > maxFileSize:
		return nil, "file too large to preview, press e to open it"
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err.Error()
	}
	if bytes.IndexByte(b, 0) >= 0 {
		return nil, "binary file"
	}
	if len(b) == 0 {
		return nil, "empty file"
	}
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	for i := range lines {
		lines[i] = clean(lines[i])
	}
	return lines, ""
}

// painter colors the lines of one preview. Highlighting takes about a tenth of
// a millisecond a line, far longer than the rest of building a preview, so a
// first pass colors only the start and a second one, later, all of it. A nil
// painter colors everything.
type painter struct {
	ctx  context.Context // ends a second pass that is no longer wanted
	left int             // lines still to color
	cut  bool            // some were left plain
}

// highlight tokenises src as one block and returns the spans of each line.
func (p *painter) highlight(path string, src []string) [][]Span {
	out := make([][]Span, len(src))
	for i, s := range src {
		out[i] = []Span{{chroma.Text, s}}
	}
	n := len(src)
	if p != nil && p.ctx == nil {
		n = min(n, p.left)
		p.left -= n
	}
	lexer := lexers.Match(filepath.Base(path))
	if lexer == nil {
		return out
	}
	if n < len(src) {
		p.cut = true
	}
	if n == 0 {
		return out
	}
	// The lexer is given no more than is colored, as it reads all it is given
	// before the first token.
	it, err := chroma.Coalesce(lexer).Tokenise(nil, strings.Join(src[:n], "\n"))
	if err != nil {
		return out
	}
	clear(out[:n])
	line := 0
	for tok := it(); tok != chroma.EOF; tok = it() {
		if p != nil && p.ctx != nil && p.ctx.Err() != nil {
			break // the preview is thrown away
		}
		for i, part := range strings.Split(tok.Value, "\n") {
			if i > 0 {
				line++
			}
			if part != "" && line < n {
				out[line] = append(out[line], Span{tok.Type, part})
			}
		}
	}
	return out
}

// FileDoc shows a whole file, marking the lines in added.
func (r *Repo) FileDoc(path string, added map[int]bool, p *painter) Doc {
	src, problem := readText(filepath.Join(r.Root, path))
	if problem != "" {
		return note(problem)
	}
	spans := p.highlight(path, src)
	d := Doc{Lines: make([]Line, len(src))}
	for i, s := range src {
		k := Context
		if added[i+1] {
			k = Added
		}
		d.Lines[i] = Line{Kind: k, Num: i + 1, At: i + 1, Text: s, Spans: spans[i]}
	}
	return d
}

// DiffDoc shows the uncommitted changes to one file, compared with base.
func (r *Repo) DiffDoc(c Change, base string, p *painter) Doc {
	if c.Status == '?' {
		all := map[int]bool{}
		src, _ := readText(filepath.Join(r.Root, c.Path))
		for i := range src {
			all[i+1] = true
		}
		return r.FileDoc(c.Path, all, p)
	}
	if fp, err := os.Lstat(filepath.Join(r.Root, c.Path)); err == nil && fp.Size() > maxFileSize {
		return note("file too large to preview, press e to open it")
	}
	args := []string{"diff", "--no-color", "--no-ext-diff", "--no-textconv", "-M",
		"--src-prefix=a/", "--dst-prefix=b/", base, "--"}
	if c.Orig != "" {
		args = append(args, c.Orig)
	}
	out, err := git(r.Root, append(args, c.Path)...)
	if err != nil {
		return note(err.Error())
	}
	return parseDiff(c.Path, out, p)
}

// TurnDoc shows what one file changed between two snapshots.
func (r *Repo) TurnDoc(c Change, start, end string, p *painter) Doc {
	s, err := openStore(r.Root)
	if err != nil {
		return note(err.Error())
	}
	args := []string{"diff", "--no-color", "--no-ext-diff", "--no-textconv", "-M",
		"--src-prefix=a/", "--dst-prefix=b/", start, end, "--"}
	if c.Orig != "" {
		args = append(args, c.Orig)
	}
	out, err := gitEnv(r.Root, s.env(), append(args, c.Path)...)
	if err != nil {
		return note(err.Error())
	}
	if len(out) > maxFileSize {
		return note("diff too large to preview, press e to open the file")
	}
	return parseDiff(c.Path, out, p)
}

// turnDocs shows what several files changed between two snapshots, by path,
// with one run of git.
func (r *Repo) turnDocs(changes []Change, start, end string, p *painter) (map[string]Doc, error) {
	s, err := openStore(r.Root)
	if err != nil {
		return nil, err
	}
	// A very large file is left as "binary", rather than read into memory.
	args := []string{"-c", "core.bigFileThreshold=1m", "diff", "--no-color", "--no-ext-diff", "--no-textconv", "-M",
		"--src-prefix=a/", "--dst-prefix=b/", start, end, "--"}
	for _, c := range changes {
		if c.Orig != "" {
			args = append(args, c.Orig)
		}
		args = append(args, c.Path)
	}
	out, err := gitEnv(r.Root, s.env(), args...)
	if err != nil {
		return nil, err
	}
	files, _, err := gitdiff.Parse(bytes.NewReader(out))
	if err != nil {
		return nil, fmt.Errorf("could not parse diff: %w", err)
	}
	byPath := map[string][]*gitdiff.File{}
	for _, f := range files {
		p := f.NewName
		if f.IsDelete {
			p = f.OldName
		}
		byPath[p] = append(byPath[p], f)
	}
	docs := map[string]Doc{}
	for _, c := range changes {
		docs[c.Path] = diffLines(c.Path, byPath[c.Path], p)
	}
	return docs, nil
}

func parseDiff(path string, patch []byte, p *painter) Doc {
	files, _, err := gitdiff.Parse(bytes.NewReader(patch))
	if err != nil {
		return note("could not parse diff: " + err.Error())
	}
	return diffLines(path, files, p)
}

// diffLines lays out the parsed diff of one file.
func diffLines(path string, files []*gitdiff.File, p *painter) Doc {
	var d Doc
	for _, f := range files {
		if f.IsBinary {
			return note("binary file")
		}
		for _, frag := range f.TextFragments {
			d.Lines = append(d.Lines, Line{Kind: Hunk, At: max(1, int(frag.NewPosition)),
				Text: clean(fmt.Sprintf("@@ %d %s", frag.NewPosition, frag.Comment))})

			// Highlight old and new sides separately so each reads as real code.
			var oldSrc, newSrc []string
			for _, l := range frag.Lines {
				s := clean(l.Line)
				if l.Op != gitdiff.OpAdd {
					oldSrc = append(oldSrc, s)
				}
				if l.Op != gitdiff.OpDelete {
					newSrc = append(newSrc, s)
				}
			}
			oldSpans, newSpans := p.highlight(path, oldSrc), p.highlight(path, newSrc)

			o, n := 0, 0
			oldNum, newNum := int(frag.OldPosition), int(frag.NewPosition)
			for _, l := range frag.Lines {
				line := Line{Text: clean(l.Line), At: max(1, newNum)}
				switch l.Op {
				case gitdiff.OpAdd:
					line.Kind, line.Num, line.Spans = Added, newNum, newSpans[n]
					n, newNum = n+1, newNum+1
				case gitdiff.OpDelete:
					line.Kind, line.Num, line.Spans = Deleted, oldNum, oldSpans[o]
					o, oldNum = o+1, oldNum+1
				default:
					line.Kind, line.Num, line.Spans = Context, newNum, newSpans[n]
					line.Old = oldNum
					o, n, oldNum, newNum = o+1, n+1, oldNum+1, newNum+1
				}
				d.Lines = append(d.Lines, line)
			}
		}
	}
	if len(d.Lines) == 0 {
		return note("no content changes (rename or mode change)")
	}
	return d
}

// AddedLines returns the working-file line numbers that a diff added.
func (d Doc) AddedLines() map[int]bool {
	m := map[int]bool{}
	for _, l := range d.Lines {
		if l.Kind == Added {
			m[l.Num] = true
		}
	}
	return m
}

// FirstDifference is where d first diverges from old, or -1.
func (d Doc) FirstDifference(old Doc) int {
	for i, l := range d.Lines {
		if i >= len(old.Lines) || l.Text != old.Lines[i].Text || l.Kind != old.Lines[i].Kind {
			return i
		}
	}
	return -1
}
