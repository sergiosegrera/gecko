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

## Config

gecko reads `~/.config/gecko/config.json` (under `$XDG_CONFIG_HOME` if set). Every
setting is optional, and these are the defaults:

```json
{
  "wrap": true,
  "split": false,
  "hidden": false,
  "follow": false,
  "sync": true,
  "icons": true,
  "theme": "auto"
}
```

The toggles (`w`, `s`, `.`, `f`, `a`, `t`) write their setting there, so gecko
opens the way you left it. Flags win over the file for that run and are not
saved. After `t`, set `theme` back to `auto` to follow the terminal again.

## Turns

Press `3` to see what each prompt changed, newest first. Each turn shows its
prompt (or its files, when no hook gave one), size and age, and `●` until you
have looked at it. Selecting a turn previews its details and every diff in one
scroll: `enter` goes into it, `]f` `[f` move between its files and `]t` `[t`
between turns. A turn is the
difference between snapshots of the working tree taken when the agent starts and
stops, so it includes edits made by shell commands, and also anything you or
another agent changed in the meantime. Gitignored files are left out.

In [Rex](https://www.superlogical.com/rex), gecko needs no setup: it records the
turns of the Claude Code, pi and other agents in your session while it runs. It
also shows the repository of the focused agent, or of one in the active tab.
Press `a` or pass `-sync=false` to stay put; giving a directory does the same.

With neither Rex nor hooks, gecko groups edits instead: what changes while it is
open becomes an `edits` turn, closed after 30 quiet seconds. A long pause in an
agent's work splits it in two, and your own edits count too.

Hooks add the prompt to each turn, and record turns when gecko is closed or
outside Rex. They run `gecko`, which must be on your `PATH`.

```sh
# Claude Code, as slash commands
/plugin marketplace add sergiosegrera/gecko
/plugin install gecko@gecko

# pi
pi install git:github.com/sergiosegrera/gecko
```

Snapshots and prompts are kept for a week in your user cache directory. Nothing
is staged and the repository's index, objects and refs are left alone, though
git's clean filters (Git LFS, say) do run, and may keep files under `.git`.
Untracked files over 10 MB are left out.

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
| `space` | open or close a folder or turn, else page down |
| `]c` `[c`, `n` `N` | next / previous change |
| `/` | filter files, or search the preview |
| `]f`, `[f` | next / previous file |
| `tab`, `1`, `2`, `3` | changes / files / turns |
| `a` | sync with the focused Rex agent |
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
`split`, `sync`, `follow` and `hidden`.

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
