# gecko

<p align="center"><img src="docs/gecko.png" alt="A green gecko seen from above" width="320"></p>

A small, read-only viewer for what changed in a git repository, built to sit
next to a coding agent. It shows your uncommitted work, the files around it and
what each prompt to the agent changed.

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

Binaries for macOS and Linux are also on the
[releases page](https://github.com/sergiosegrera/gecko/releases).

gecko uses `git` to show changes, and `$VISUAL`, `$EDITOR` or `nvim` to open
files. That is all it needs: Rex, the agent hooks and the GitHub CLI each add to
it, and are optional.

## Usage

```sh
gecko [flags] [dir]
```

| Flag | Effect |
| --- | --- |
| `-follow` | start in follow mode |
| `-theme` | `auto` (default), `dark` or `light` |
| `-icons=false` | no file icons, for fonts without them |
| `-sync=false` | in Rex, stay in one repository |
| `-version` | print the version |

The list is on the left, the preview on the right, over your terminal's own
background. Below 90 columns they take turns: `l` opens the preview at full
width and `h` goes back.

There are three views: **changes** (`1`: staged, unstaged and untracked),
**files** (`2`) and **turns** (`3`). gecko never stages or commits, and never
takes git's index lock.

| Key | Action |
| --- | --- |
| `j` `k`, `gg` `G`, `ctrl-d` `ctrl-u` | move |
| `J` `K` | scroll the preview from the list |
| `l` / `enter`, `h` / `esc` | into the preview or folder, back out |
| `space` | open or close a folder or turn, else page down |
| `tab`, `1`, `2`, `3` | changes / files / turns |
| `]c` `[c`, `n` `N` | next / previous change |
| `]f` `[f` | next / previous file |
| `]t` `[t` | next / previous turn |
| `/` | filter files, or search the preview |
| `e`, `E` | open in your editor here, or in a Rex split |
| `o` | open the pull request in a browser |
| `m`, `M` | toggle seen, mark all seen |
| `f` | follow the latest edit |
| `a` | sync with the focused Rex agent |
| `w`, `H` `L` | wrap, scroll sideways |
| `s` | compare before and after side by side |
| `.` | show or hide dotfiles (hidden by default; gitignored files never show) |
| `t` | dark / light |
| `r` | reload |
| `?`, `q` | help, quit |

The right side of the footer shows the toggles in effect: `wrap` or `nowrap`,
`split`, `sync`, `follow` and `hidden`.

The top line shows the branch, the selected file, its line counts and its place
in the list. When the branch has an open pull request, its number follows the
branch name. This uses the [GitHub CLI](https://cli.github.com): without `gh`,
or when signed out, you just see the branch.

`●` marks a file that changed since you last looked at it. A file counts as
looked at once you move to it or around in it. This is remembered in your user
cache directory, and shared by every gecko open on the repository.

Images (PNG, JPEG, GIF) are shown as pictures in terminals that can draw them,
including Rex, Ghostty and kitty, and as colored blocks elsewhere. File icons
need a Nerd Font, which Rex includes.

Outside a git repository, gecko is a plain file browser: there are no changes or
turns, follow mode or pull request. It reads only the folders you open, so it is
quick even in your home directory, and `/` searches only those.

## Turns

Press `3` to see what each prompt changed, newest first. Each turn shows its
prompt (or its files, when the prompt isn't known), line counts and age. A turn
still running shows `◌` and `live`; a finished one shows `●` until you have
looked at it. Selecting a turn previews its details and every diff in one
scroll. `enter` goes into it, `l` lists its files, and `]f` `[f` move between
files in the diff.

A turn is the difference between snapshots of the working tree taken when it
starts and ends, so it includes edits made by shell commands and inside
submodules, and also anything you or another agent changed in the meantime.

gecko learns where turns start and end from whichever of these it has:

| Source | Prompt shown | Records while gecko is closed |
| --- | --- | --- |
| [Agent hooks](#agent-hooks) | yes | yes |
| [Rex](#rex) | no | no |
| Neither | no | no |

With neither, gecko groups edits: what changes while it is open becomes an
`edits` turn, closed after 30 quiet seconds. A long pause in an agent's work
splits it in two, and your own edits count too.

### Agent hooks

Hooks for Claude Code and pi run `gecko hook`, so `gecko` must be on your
`PATH`. Install gecko first.

```sh
# Claude Code, as slash commands
/plugin marketplace add sergiosegrera/gecko
/plugin install gecko@gecko

# pi
pi install git:github.com/sergiosegrera/gecko
```

### Rex

In [Rex](https://www.superlogical.com/rex), gecko needs no setup: while it runs,
it records the turns of the Claude Code, pi, Codex, OpenCode and Amp agents in
your session, as far as they report their status to Rex. It also shows the
repository of the focused agent, or of one in the active tab. Press `a` or pass
`-sync=false` to stay put; giving a directory does the same.

Claude Code reports that it is working while a background agent runs, even as
it waits for you, so without the hooks those turns run together.

### What is kept

Turns, prompts and snapshots are kept in your user cache directory: the last 50
turns of each repository, for up to a week. Nothing is staged and the
repository's index, objects and refs are left alone, though git's clean filters
(Git LFS, say) do run, and may keep files under `.git`. Gitignored files and
untracked files over 10 MB are left out.

## Config

gecko reads `~/.config/gecko/config.json` (under `$XDG_CONFIG_HOME` if set).
Every setting is optional, and these are the defaults:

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

## Develop

```sh
go test ./...
GOBIN=~/.local/bin go install -ldflags='-s -w' .   # build and install
```

## Release

Push a version tag. GitHub Actions runs the tests, builds the binaries, creates
the release and updates the cask in `sergiosegrera/homebrew-tap`.

```sh
git tag v1.2.3
git push origin v1.2.3
```

Libraries: Bubble Tea and Lip Gloss (UI), go-gitdiff (patch parsing), Chroma
(syntax highlighting), sahilm/fuzzy (filtering). Git itself does the diffing.

## License

[MIT](LICENSE)
