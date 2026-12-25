package main

import (
	"fmt"
	"strings"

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
	if n := len(m.all.changes) - len(m.changes); m.view == ChangesView && n > 0 {
		message, hint = fmt.Sprintf("hidden changes: %d", n), "press . to show them"
	}

	centered := func(width int, c cell) string {
		pad := cell{strings.Repeat(" ", max(0, (w-width)/2)), t.Dim, false}
		return bar(w, "", pad, c)
	}
	var block []string
	// Use the biggest gecko that fits; tiny panes get only the words.
	for _, art := range geckos {
		width := 0
		for _, l := range art {
			width = max(width, ansi.StringWidth(l))
		}
		if w >= width && h >= len(art)+3 {
			for _, l := range art {
				block = append(block, centered(width, cell{l, t.Dim, false}))
			}
			block = append(block, bar(w, ""))
			break
		}
	}
	block = append(block,
		centered(ansi.StringWidth(message), cell{message, t.Muted, false}),
		centered(ansi.StringWidth(hint), cell{hint, t.Dim, false}))

	out := make([]string, 0, h)
	for len(out) < (h-len(block))/2 {
		out = append(out, bar(w, ""))
	}
	out = append(out, block...)
	for len(out) < h {
		out = append(out, bar(w, ""))
	}
	return out[:h]
}
