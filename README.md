# gecko

<p align="center"><img src="docs/gecko.png" alt="A green gecko seen from above" width="320"></p>

A small, read-only viewer for what changed in a git repository, built to sit
next to a coding agent.

![gecko showing a file list beside a syntax highlighted diff](docs/diff.png)

<details>
<summary>More screenshots: side by side, and the light theme</summary>

![Before and after, side by side](docs/split.png)

![The light theme](docs/light.png)

</details>

## Install

```sh
brew install --cask sergiosegrera/tap/gecko
# or: go install github.com/sergiosegrera/gecko@latest
```

gecko uses `git` to show changes, and `$VISUAL`, `$EDITOR` or `nvim` to open files.

```sh
gecko          # or: gecko -follow, gecko -theme light, gecko path/to/repo
```

## Develop

```sh
go test ./...
GOBIN=~/.local/bin go install -ldflags='-s -w' .   # build and install
```

## Release

Push a version tag. GitHub Actions builds the binaries, creates the release and
updates the cask in `sergiosegrera/homebrew-tap`.

```sh
git tag v0.1.0
git push origin v0.1.0
```

Outside a git repository, gecko is a plain file browser: there is no changes
view, follow mode or pull request. It reads only the folders you open, so it is
quick even in your home directory, and `/` searches only those.

The list is on the left, the preview on the right, over your terminal's own
background. Below 90 columns they take turns: `l` opens the preview at full
width and `h` goes back. It shows uncommitted work (staged, unstaged and untracked). It never stages or
commits, and it never takes git's index lock.

| Key | Action |
| --- | --- |
| `j` `k`, `gg` `G`, `ctrl-d` `ctrl-u` | move |
| `J` `K` | scroll the preview from the list |
| `l` / `enter`, `h` / `esc` | into the preview or folder, back out |
| `]c` `[c`, `n` `N` | next / previous change |
| `/` | filter files, or search the preview |
| `]f`, `[f` | next / previous file |
| `tab`, `1`, `2` | changes / files |
| `e`, `E` | open in nvim here, or in a Rex split |
| `o` | open the pull request in a browser |
| `m`, `M` | toggle seen, mark all seen |
| `f` | follow the latest edit |
| `w`, `H` `L` | wrap, scroll sideways |
| `s` | compare before and after side by side |
| `.` | show or hide dotfiles (hidden by default; gitignored files never show) |
| `t` | dark / light (follows the terminal by default) |
| `?`, `q` | help, quit |

The right side of the footer shows the toggles in effect: `wrap` or `nowrap`,
`split`, `follow` and `hidden`.

Images (PNG, JPEG, GIF) are shown as pictures in terminals that can draw them,
including Rex, Ghostty and kitty, and as colored blocks elsewhere.

When the branch has an open pull request, its number appears after the branch
name. This uses the [GitHub CLI](https://cli.github.com): without `gh`,
or when signed out, you just see the branch.

The top line shows the branch, the selected file, its line counts and its place
in the list. File icons need a Nerd Font, which Rex includes; elsewhere install
one or run `gecko -icons=false`.

`●` marks a file that changed since you last looked at it. A file counts as
looked at once you move to it or around in it. This is remembered in your user
cache directory, not in the repository.

Libraries: Bubble Tea and Lip Gloss (UI), go-gitdiff (patch parsing), Chroma
(syntax highlighting), sahilm/fuzzy (filtering). Git itself does the diffing.

## License

[MIT](LICENSE)
