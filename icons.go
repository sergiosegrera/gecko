package main

import (
	"path"
	"strings"
)

// Icons are Nerd Font glyphs. Rex ships the font; other terminals may need one
// installed, or gecko -icons=false.
const (
	iconFile       = "\uf15b"
	iconFolder     = "\uf07b"
	iconFolderOpen = "\uf07c"
)

type icon struct {
	glyph string
	color func(Theme) string
}

var (
	red    = func(t Theme) string { return t.Red }
	green  = func(t Theme) string { return t.Green }
	yellow = func(t Theme) string { return t.Yellow }
	blue   = func(t Theme) string { return t.Blue }
	purple = func(t Theme) string { return t.Purple }
	cyan   = func(t Theme) string { return t.Cyan }
	orange = func(t Theme) string { return t.Orange }
	muted  = func(t Theme) string { return t.Muted }
)

var iconsByName = map[string]icon{
	".gitignore": {"\ue702", orange}, ".gitattributes": {"\ue702", orange}, ".gitmodules": {"\ue702", orange},
	"license": {"\ue60a", yellow}, "dockerfile": {"\ue7b0", blue}, "go.sum": {"\uf023", muted},
}

var iconsByExt = map[string]icon{
	".go": {"\ue627", cyan}, ".mod": {"\ue627", cyan},
	".md": {"\ue73e", blue}, ".mdx": {"\ue73e", blue}, ".txt": {"\uf0f6", muted},
	".json": {"\ue60b", yellow}, ".yml": {"\ue615", purple}, ".yaml": {"\ue615", purple},
	".toml": {"\ue615", muted}, ".lock": {"\uf023", muted},
	".ts": {"\ue628", blue}, ".tsx": {"\ue7ba", cyan}, ".js": {"\ue74e", yellow}, ".mjs": {"\ue74e", yellow},
	".jsx": {"\ue7ba", cyan}, ".html": {"\ue736", orange}, ".css": {"\ue749", blue},
	".py": {"\ue73c", yellow}, ".rs": {"\ue7a8", orange}, ".rb": {"\ue739", red},
	".swift": {"\ue755", orange}, ".lua": {"\ue620", blue},
	".sh": {"\ue795", green}, ".zsh": {"\ue795", green}, ".bash": {"\ue795", green},
}

func iconFor(p string) icon {
	name := strings.ToLower(path.Base(p))
	if i, ok := iconsByName[name]; ok {
		return i
	}
	if i, ok := iconsByExt[path.Ext(name)]; ok {
		return i
	}
	return icon{iconFile, muted}
}
