package main

import (
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

const (
	maxImageFile   = 20 << 20 // bytes
	maxImagePixels = 40e6     // decoding takes 4 bytes a pixel
	maxImageSide   = 1200     // larger pictures are shrunk before they are kept
	// restFor is how long a picture passed to in a run of moves stays selected
	// before it is read and drawn. It is longer than the time between two
	// repeats of a held key.
	restFor = 120 * time.Millisecond
)

type restMsg struct{ n int }

func isImage(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".png", ".jpg", ".jpeg", ".gif":
		return true
	}
	return false
}

// ImageDoc previews a picture, with its size on the line above it.
func (r *Repo) ImageDoc(p string) Doc {
	full := filepath.Join(r.Root, p)
	st, err := os.Lstat(full)
	switch {
	case err != nil:
		return note("image was deleted")
	case !st.Mode().IsRegular():
		return note("not a regular file")
	case st.Size() > maxImageFile:
		return note("image too large to preview")
	}
	f, err := os.Open(full)
	if err != nil {
		return note(err.Error())
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return note("could not read image")
	}
	if float64(cfg.Width)*float64(cfg.Height) > maxImagePixels {
		return note("image too large to preview")
	}
	if _, err := f.Seek(0, 0); err != nil {
		return note(err.Error())
	}
	img, _, err := image.Decode(f)
	if err != nil {
		return note("could not read image")
	}
	d := note(fmt.Sprintf("%d × %d px · %s", cfg.Width, cfg.Height, size(st.Size())))
	d.Image = shrink(img, maxImageSide)
	return d
}

func size(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d B", n)
}

// shrink scales img down so neither side is longer than limit, averaging the
// pixels that merge.
func shrink(img image.Image, limit int) image.Image {
	b := img.Bounds()
	long := max(b.Dx(), b.Dy())
	if long <= limit {
		return img
	}
	w, h := max(1, b.Dx()*limit/long), max(1, b.Dy()*limit/long)
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		y0, y1 := b.Min.Y+y*b.Dy()/h, b.Min.Y+(y+1)*b.Dy()/h
		for x := range w {
			x0, x1 := b.Min.X+x*b.Dx()/w, b.Min.X+(x+1)*b.Dx()/w
			var sum [4]uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					r, g, bl, a := img.At(sx, sy).RGBA()
					sum[0], sum[1], sum[2], sum[3] = sum[0]+uint64(r), sum[1]+uint64(g), sum[2]+uint64(bl), sum[3]+uint64(a)
				}
			}
			n := uint64((y1-y0)*(x1-x0)) * 257
			o := out.PixOffset(x, y)
			for i := range sum {
				out.Pix[o+i] = uint8(sum[i] / n)
			}
		}
	}
	return out
}

// restOn is the key of the preview being timed: the one being built, or else
// the picture on screen.
func (m *Model) restOn() string {
	switch {
	case m.want != nil:
		return m.want.key
	case m.doc.Image != nil:
		return m.docKey
	}
	return ""
}

// rest times how long the selection stays on what restOn names, and notes
// whether it was reached after a pause rather than in a run of quick moves, as
// from a held key or a wheel.
func (m *Model) rest() tea.Cmd {
	key := m.restOn()
	if !m.async || key == m.resting {
		return nil
	}
	m.resting, m.rested = key, false
	m.rests++
	if key == "" {
		return nil
	}
	now := time.Now()
	m.paused = now.Sub(m.movedAt) > restFor
	m.movedAt = now
	n := m.rests
	return tea.Tick(restFor, func(time.Time) tea.Msg { return restMsg{n} })
}

// still is whether the selection has stayed put long enough.
func (m *Model) still() bool { return m.rested && m.resting == m.restOn() }

// awaited is whether the preview being built is of another file than the one
// held, and whether it is a picture.
func (m *Model) awaited() (other, picture bool) {
	if m.want == nil || m.want.path == m.docPath {
		return false, false
	}
	return true, m.want.turn == nil && isImage(m.want.path)
}

// settled is whether a picture selected now is one to read and draw: at once
// after a pause, else once still, to see where the run of moves ends.
func (m *Model) settled() bool { return m.resting == m.restOn() && (m.paused || m.rested) }

// moving is whether a picture is selected and may yet be scrolled past. Reading
// one is slow, and drawing it holds up key presses, so neither is done for
// those passed over.
func (m *Model) moving() bool {
	other, picture := m.awaited()
	if !other {
		picture = m.want == nil && m.doc.Image != nil
	}
	return m.async && picture && !m.settled()
}

// loading is whether to say so in place of the preview. A picture says so at
// once, as it always takes a while, and so the last one is not drawn again in
// the meantime. Anything else keeps the last preview up until it has been
// slow, so as not to flicker.
func (m *Model) loading() bool {
	if other, picture := m.awaited(); other {
		return picture || m.still()
	}
	return m.moving()
}

// pictures places the previewed image over the preview pane. Bubble Tea picks
// how to draw it: real pixels where the terminal can, colored blocks elsewhere.
func (m *Model) pictures() []tea.Image {
	if m.doc.Image == nil || m.loading() || m.help || !m.previewing() || len(m.items) == 0 {
		return nil
	}
	x := 0
	if !m.narrow() {
		x = m.listWidth() + gap
	}
	// One row for the header and one for the image's size.
	width, height := m.docWidth()-2, m.docHeight()-2
	if width < 1 || height < 1 {
		return nil
	}
	return []tea.Image{{Image: m.doc.Image, Key: m.docKey, X: x + 1, Y: 2, Width: width, Height: height}}
}
