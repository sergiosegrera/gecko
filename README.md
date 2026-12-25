# gecko

A small, read-only viewer for what changed in a git repository, built to sit
next to a coding agent.

```sh
GOBIN=~/.local/bin go install -ldflags='-s -w' .   # build and install
gecko          # or: gecko -follow, gecko -theme light, gecko path/to/repo
```

It shows uncommitted work (staged, unstaged and untracked). It never stages or
commits, and it never takes git's index lock.

| Key | Action |
| --- | --- |
| `j` `k`, `gg` `G`, `ctrl-d` `ctrl-u` | move |
| `J` `K` | scroll the preview from the list |
| `l` / `enter`, `h` / `esc` | into the preview or folder, back out |
| `]c` `[c`, `n` `N` | next / previous change |
| `/` | filter files, or search the preview |
| `tab`, `1`, `2` | changes / files |
| `e`, `E` | open in nvim here, or in a Rex split |
| `m`, `M` | toggle seen, mark all seen |
| `f` | follow the latest edit |
| `w`, `H` `L` | wrap, scroll sideways |
| `t` | dark / light (follows the terminal by default) |
| `?`, `q` | help, quit |

`●` marks a file that changed since you last looked at it. A file counts as
looked at once you move to it or around in it. This is remembered in your user
cache directory, not in the repository.

Libraries: Bubble Tea and Lip Gloss (UI), go-gitdiff (patch parsing), Chroma
(syntax highlighting), sahilm/fuzzy (filtering). Git itself does the diffing.
