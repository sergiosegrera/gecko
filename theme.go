package main

import "github.com/alecthomas/chroma/v2"

// Theme colors come from navarasu/onedark.nvim ("darker" and "light").
type Theme struct {
	Name                                           string
	Bg, BgAlt, BgSel, Fg, Dim, Muted               string
	Red, Green, Yellow, Blue, Purple, Cyan, Orange string
	DiffAdd, DiffDel                               string
}

var darker = Theme{
	Name: "dark", Bg: "#1f2329", BgAlt: "#282c34", BgSel: "#323641",
	Fg: "#a0a8b7", Dim: "#535965", Muted: "#7a818e",
	Red: "#e55561", Green: "#8ebd6b", Yellow: "#e2b86b", Blue: "#4fa6ed",
	Purple: "#bf68d9", Cyan: "#48b0bd", Orange: "#cc9057",
	DiffAdd: "#272e23", DiffDel: "#2d2223",
}

var light = Theme{
	Name: "light", Bg: "#fafafa", BgAlt: "#f0f0f0", BgSel: "#dcdcdc",
	Fg: "#383a42", Dim: "#a0a1a7", Muted: "#818387",
	Red: "#e45649", Green: "#50a14f", Yellow: "#986801", Blue: "#4078f2",
	Purple: "#a626a4", Cyan: "#0184bc", Orange: "#c18401",
	DiffAdd: "#e2fbe4", DiffDel: "#fce2e5",
}

// Syntax returns the foreground color for a token class.
func (t Theme) Syntax(tt chroma.TokenType) string {
	switch {
	case tt.InCategory(chroma.Comment):
		return t.Dim
	case tt == chroma.KeywordType:
		return t.Yellow
	case tt == chroma.KeywordConstant:
		return t.Orange
	case tt.InCategory(chroma.Keyword):
		return t.Purple
	case tt.InSubCategory(chroma.LiteralString):
		return t.Green
	case tt.InSubCategory(chroma.LiteralNumber):
		return t.Orange
	case tt == chroma.NameFunction:
		return t.Blue
	case tt == chroma.NameClass, tt == chroma.NameNamespace:
		return t.Yellow
	case tt == chroma.NameBuiltin:
		return t.Cyan
	case tt == chroma.NameTag:
		return t.Red
	case tt == chroma.NameAttribute, tt == chroma.NameDecorator:
		return t.Orange
	}
	return t.Fg
}
