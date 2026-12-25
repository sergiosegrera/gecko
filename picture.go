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

	tea "charm.land/bubbletea/v2"
)

const (
	maxImageFile   = 20 << 20 // bytes
	maxImagePixels = 40e6     // decoding takes 4 bytes a pixel
	maxImageSide   = 1200     // larger pictures are shrunk before they are kept
)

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

// pictures places the previewed image over the preview pane. Bubble Tea picks
// how to draw it: real pixels where the terminal can, colored blocks elsewhere.
func (m *Model) pictures() []tea.Image {
	if m.doc.Image == nil || m.help || !m.previewing() || len(m.items) == 0 {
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
