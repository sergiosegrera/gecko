package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// The empty screen shows docs/gecko.png traced in ASCII, largest first.
var geckos = [][]string{
	{
		" .:..",
		"::::::.@         o",
		" :::::::::.   .o;:.:o",
		"  @::::*::::   ;::::.o",
		"  .:::::::::.  o;::  '",
		"   ':''`''::*.:::'`",
		"         .::::::.",
		"  . o.   ,:::::*:::.",
		" o'.:...::`':::::::::.",
		"o`':`'''`    ':::::*::.    o..o;",
		"  o:          '::::::::. ,..:::.`o",
		"               '':::::*:.:::''':.",
		"                 .:':::::::;    o`",
		"               ,:::::::::::",
		"            .o.::; '::::*::.",
		"           o:::::     ':::::.",
		"             o:':o      '::*:.",
		"             '`  '       ':::::.",
		"                           ':::*:........",
		"                             ''''''::::::::.",
		"                                       '::::",
		"                                        ;:`",
		"                                       ;'",
	},
	{
		",::.",
		"'::::@..  oo;o",
		" @::*:::  o::;o",
		" '::''::...:`",
		"      ,:*::.",
		" o,o ,:`::*::..",
		"o':'''' '::::*:.  ,oo;o",
		" o`       ':::::.,::::'",
		"           ,:::*:::  'o",
		"        o.;:':::*:;",
		"       o;::;  '':::.",
		"         o'o.   ':*:.",
		"                  '::*......",
		"                    ''''''':::",
		"                           ;:`",
		"                           '",
	},
}

// pose is what the idle gecko is doing.
type pose struct {
	blink  bool
	tail   int // index into tails
	tongue int // how far out, up to margin
	lift   int // which feet are off the ground: 1 the left ones, 2 the right
	gait   int // which of the strides the legs are in, or 0 standing
	zs     int // how much of the snore shows
	walk   int // steps from home: positive walking off, negative coming back
}

// tails holds the last two rows of each drawing in geckos, at rest and then
// swung further out.
var tails = [][3][2]string{
	{
		{"                                        ;:`", "                                       ;'"},
		{"                                        ::", "                                        ''"},
		{"                                        `:;", "                                          ':"},
	},
	{
		{"                           ;:`", "                           '"},
		{"                           ::", "                           '"},
		{"                           `:;", "                             '"},
	},
}

// snores is where each z goes in the drawings, lowest first.
var snores = [][3]int{{11, 13, 15}, {8, 9, 11}}

type beat struct {
	pose
	hold time.Duration
}

// stride is how many steps the gecko takes to leave the screen.
const stride = 24

// idleLoop takes turns through the gecko's habits, resting between them.
var idleLoop = func() []beat {
	const ms = time.Millisecond
	rest := func(d time.Duration) []beat { return []beat{{pose{}, d}} }
	blink := []beat{{pose{blink: true}, 150 * ms}}
	twice := []beat{{pose{blink: true}, 120 * ms}, {pose{}, 200 * ms}, {pose{blink: true}, 120 * ms}}
	wag := []beat{{pose{tail: 1}, 120 * ms}, {pose{tail: 2}, 250 * ms}, {pose{tail: 1}, 120 * ms}, {pose{}, 200 * ms}}
	lick := []beat{{pose{tongue: 1}, 80 * ms}, {pose{tongue: 2}, 180 * ms}, {pose{tongue: 1}, 80 * ms}, {pose{}, 150 * ms}}
	tap := []beat{{pose{lift: 1}, 180 * ms}, {pose{}, 140 * ms}, {pose{lift: 2}, 180 * ms}, {pose{}, 140 * ms}}

	var walk []beat
	step := func(n int) { walk = append(walk, beat{pose{walk: n, gait: 1 + (n+stride)/2%2, tail: n & 2}, 90 * ms}) }
	for n := 1; n <= stride; n++ {
		step(n) // off past the top left
	}
	for n := -stride; n < 0; n++ {
		step(n) // and home again from the bottom right
	}

	sleep := []beat{{pose{blink: true}, 800 * ms}}
	for range 3 {
		for z := 1; z <= 3; z++ {
			sleep = append(sleep, beat{pose{blink: true, zs: z}, 600 * ms})
		}
	}

	return slices.Concat(
		rest(2*time.Second), blink,
		rest(2*time.Second), walk,
		rest(2*time.Second), lick, lick,
		rest(3*time.Second), wag, wag,
		rest(3*time.Second), twice,
		rest(2*time.Second), tap, tap,
		rest(4*time.Second), sleep,
		rest(500*ms), twice, // waking up
	)
}()

type idleMsg struct{}

func (m *Model) showingEmpty() bool {
	return !m.help && m.loaded && len(m.items) == 0 && m.filter == "" && !m.turnsLoading()
}

// margin is the room left of each drawing for the tongue.
const margin = 2

// geckoFor picks the biggest drawing that fits, or -1 in tiny panes.
func geckoFor(w, h int) (i, width int) {
	for i, art := range geckos {
		width = 0
		for _, l := range art {
			width = max(width, margin+len(l))
		}
		if w >= width && h >= len(art)+3 {
			return i, width
		}
	}
	return -1, 0
}

// posed returns drawing i in pose p, indented by margin.
func posed(i int, p pose) []string {
	art := slices.Clone(geckos[i])
	copy(art[len(art)-2:], tails[i][p.tail][:])
	if p.gait > 0 {
		copy(art, strides[i][p.gait-1])
	}
	width := 0
	for _, l := range geckos[i] {
		width = max(width, len(l))
	}
	for j, l := range art {
		if p.blink {
			l = strings.Replace(l, "@", "-", 1)
		}
		// Lifted toes shrink to dots.
		switch p.lift {
		case 1:
			l = strings.ReplaceAll(l[:min(len(l), width/3)], "o", ".") + l[min(len(l), width/3):]
		case 2:
			l = l[:min(len(l), width/3)] + strings.ReplaceAll(l[min(len(l), width/3):], "o", ".")
		}
		art[j] = strings.Repeat(" ", margin) + l
	}
	if p.tongue > 0 {
		// The snout is the second column of the top row.
		at := margin + 1 - p.tongue
		art[0] = art[0][:at] + strings.Repeat("~", p.tongue) + art[0][at+p.tongue:]
	}
	// Each z sits higher and further right than the last, beside the head.
	for z := range p.zs {
		row, col := 2-z, margin+snores[i][z]
		art[row] = fmt.Sprintf("%-*s", col+1, art[row])
		art[row] = art[row][:col] + string("zzZ"[z]) + art[row][col+1:]
	}
	return art
}

// wander is how far from home, in columns and rows, the gecko is n steps into
// its walk. It leaves the area above the words by the top left and returns by
// the bottom right.
func wander(n, x, y, width, height, w, h int) (dx, dy int) {
	switch {
	case n > 0:
		return -n * (x + width) / stride, -n * (y + height) / stride
	case n < 0:
		return -n * (w - x) / stride, -n * (h - y) / stride
	}
	return 0, 0
}

// idle times the next step of the loop, only while the gecko is on screen.
func (m *Model) idle() tea.Cmd {
	if i, _ := geckoFor(m.width, m.bodyHeight()); !m.async || !m.showingEmpty() || i < 0 {
		m.beat = 0
		return nil
	}
	if m.idling {
		return nil
	}
	m.idling = true
	return tea.Tick(idleLoop[m.beat].hold, func(time.Time) tea.Msg { return idleMsg{} })
}

// emptyScreen fills the body when there is nothing to list.
func (m *Model) emptyScreen(w, h int) []string {
	t := m.theme
	message, hint := "working tree clean", "tab to browse files"
	if m.view == FilesView {
		message, hint = "no files", "tab for changes"
	}
	if m.repo.Plain {
		hint = ""
		if len(m.all.files) > 0 {
			hint = "press . to show hidden files"
		}
	}
	if m.view == TurnsView {
		message, hint = "no turns yet", "1 for changes"
	}
	if n := len(m.all.changes) - len(m.changes); m.view == ChangesView && n > 0 {
		message, hint = fmt.Sprintf("hidden changes: %d", n), "press . to show them"
	}

	centered := func(width int, c cell) string {
		pad := cell{strings.Repeat(" ", max(0, (w-width)/2)), t.Dim, false}
		return bar(w, "", pad, c)
	}
	words := []string{
		centered(ansi.StringWidth(message), cell{message, t.Muted, false}),
		centered(ansi.StringWidth(hint), cell{hint, t.Dim, false}),
	}
	// Tiny panes get only the words.
	i, width := geckoFor(w, h)
	height := 0
	if i >= 0 {
		height = len(geckos[i])
	}
	top := (h - len(words)) / 2 // the row the message is on
	if i >= 0 {
		top = (h-len(words)-height-1)/2 + height + 1
	}

	out := make([]string, h)
	for row := range out {
		out[row] = bar(w, "")
	}
	copy(out[max(0, top):], words)
	if i < 0 {
		return out
	}
	p := idleLoop[m.beat].pose
	x, y := (w-width)/2, top-height-1
	dx, dy := wander(p.walk, x, y, width, height, w, top)
	x, y = x+dx, y+dy
	for j, l := range posed(i, p) {
		// Clip whatever has walked past the edges or down to the words.
		if row := y + j; row >= 0 && row < top-1 {
			from, to := min(len(l), max(0, -x)), min(len(l), max(0, w-x))
			out[row] = bar(w, "", cell{strings.Repeat(" ", max(0, x)) + l[from:to], t.Dim, false})
		}
	}
	return out
}
