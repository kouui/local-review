# local-review

[中文](README_cn.md) / English / [日本語](README_jp.md)

Review your agent's changes in the browser like a GitHub pull request: you leave comments or ask in the chat, and the agent reads them and replies from the command line. No push, one binary, and all it needs at runtime is `git`.

[![CI](https://github.com/kouui/local-review/actions/workflows/ci.yml/badge.svg)](https://github.com/kouui/local-review/actions/workflows/ci.yml) [![Release](https://img.shields.io/github/v/release/kouui/local-review)](https://github.com/kouui/local-review/releases) [![Go](https://img.shields.io/github/go-mod/go-version/kouui/local-review)](go.mod) [![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

![A diff with review threads the agent has answered, and the chat panel with an answer and suggested follow-ups (the UI in Chinese; it follows your browser's language, and the language menu in the header switches to English or Japanese)](docs/ui.png)

## Why

Agents write code faster than you can review it. The usual options are scrolling through `git diff` in a terminal and retyping file names and line numbers into the agent's prompt, or pushing a WIP branch and opening a PR just to get a review UI. **local-review** gives you the PR UI without the push: comment right where the problem is, and the agent gets each comment with its file, lines and code.

## Quick start

```sh
# Install the binary for your platform from Releases (Linux, macOS; Windows best-effort; amd64, arm64)
# into a directory on your PATH, e.g. /usr/local/bin (or, without sudo, ~/.local/bin if it's on PATH):
curl -fsSL https://github.com/kouui/local-review/releases/latest/download/local-review_linux_amd64.tar.gz | sudo tar xz -C /usr/local/bin local-review
# or build it with Go 1.24+
go install github.com/kouui/local-review/cmd/local-review@latest
# Then, in the repo or worktree your agent works in, open the review page:
local-review serve --base main    # without --base, the base is origin/HEAD
```

Hover a line and click **+** to comment (drag for a range). Comments stay drafts until you click **Submit review**; then the agent sees them. Only you resolve a thread. No repo at hand? `docs/example/make-example.sh /tmp/tipcalc` makes one with a `feature/split-bill` branch to review.

## Connect your agent

At the start of a review, give your agent these instructions in the conversation; `local-review prompt` prints them. In an agent that runs a shell command you type after `!` (Claude Code, for one), type `! local-review prompt`: its output lands in the conversation, and the agent has them.

```text
I review your changes in local-review, and only I resolve threads. Run `local-review watch --once`
in the background, not in the foreground (it would block you until I send something, or hit a timeout).
When it prints a line and exits, handle what it reports as below, then start it again in the background.
- a review or a reply: run `local-review list`, make the changes, and answer every comment with
  `local-review reply <id> -m "..."` (add --addressed when you changed the code).
- a chat message: run `local-review chat` and answer with `local-review chat -m "..."`.
```

Any agent that runs shell commands can follow them. They are only needed while you review, so give them when a review starts rather than load them into every session. To keep them at hand, save the output as a skill yourself: add the header your tool needs and put it in your skills directory, a plugin or a marketplace.

`local-review status --hook` can also serve as Claude Code's `UserPromptSubmit` hook, adding a reminder of what's waiting to each prompt you send; we don't recommend it.

## How it works

1. **You** comment in the browser and submit, or ask in the chat. It all goes to a state file in the repo's git directory.
2. **The agent**, following the instructions of `local-review prompt`, runs `local-review watch --once` in the background and hears about it when that exits, reads it with `local-review list` or `local-review chat`, edits the code, answers with `local-review reply` or `local-review chat -m`, and starts the watch again. A watch that starts while something is already waiting reports it at once.
3. **The page** shows the answers within seconds. You resolve the thread, or reply to send it back to the agent.

## Features

- **Every diff you need**: the branch vs its base (uncommitted and untracked files included), one commit at a time, uncommitted changes only, **since your last review**, against any commit, or a stack of branches (`stack.conf`). Side-by-side, hide whitespace, files grouped as code / tests / resources / project.
- **Comments on lines, ranges, whole files, text or HTML elements.** When the code changes they move with it; when it's gone they're marked outdated.
- **Chat with the agent** about the change, quoting code. It can offer follow-ups you send with one click, and the page shows whether an agent is watching.
- **Snapshot view** of the working tree or any commit, with syntax highlighting, and a **rendered HTML preview** where you pick an element or select text to comment on. Images (PNG, JPG, GIF, WebP, SVG…) show as images, fit to the width; click for the actual size. **Ignored files** (off by default, remembered per repo) also lists what git ignores, muted, to read, comment on and edit; ignored folders such as `node_modules` open on demand. They are never in a diff. Right-click a file or folder to download it (a folder as a zip of what the tree lists), in the working tree or at a commit.
- **Edit in place**: a plain-text editor and file operations (new, rename/move, copy, delete to a restorable trash). Comments follow edits and renames.
- **Many worktrees, one server**: run `local-review serve` in each; the first starts the server (port 7400), the others join it and appear in a switcher.
- Dark mode (follows your system), Chinese, English and Japanese UI (follows your browser's language), shortcuts (`r` refresh, `[` `]` commits, `f` files, `s` side-by-side, `c` chat). In narrower windows (1024px and up work well) the chat opens over the diff instead of squeezing it, and below 960px so does the file tree.

| Comment on a rendered page | Edit files without leaving the review |
|---|---|
| ![HTML preview with element and text comments](docs/html-preview.png) | ![The editor with unsaved changes and the file tree's menu](docs/editor.png) |

## CLI

| Command | What it does |
|---|---|
| `local-review serve --base main --no-open` | Serve this worktree's review page (`serve` is the default command) |
| `local-review watch --once` | Print what is waiting, then a line per new review, reply or chat message (`--once`: exit after the first report; agents run it in the background and start it again) |
| `local-review prompt` | The instructions to give your agent at the start of a review, as plain text |
| `local-review list --all --json` | Open comments as Markdown, or JSON ([schema](docs/schema/comments-v2.schema.json)); `--all` adds answered ones; `--archived`: what `clean` archived |
| `local-review reply <id> --addressed -m "Fixed"` | Answer a comment; `--addressed`: the code changed; without `-m`, reads stdin |
| `local-review chat -m "..." --suggest "Add a test"` | Answer the chat (`-m -` reads stdin); without `-m`, print it; `--working`: show you're on it |
| `local-review status --hook` | Comment counts; with `--hook`, a reminder only when something is waiting |
| `local-review worktrees` | The worktrees the server serves; `local-review detach` stops serving this one |
| `local-review clean --dry-run` | Archive resolved threads and answered chat (unanswered messages stay), drop old snapshots, stop serving; `--all --force` discards everything |

## Your code stays local

The server listens on 127.0.0.1 only and makes no outbound requests. Nothing is committed or pushed:

- `<git-dir>/local-review/state.json` holds a worktree's comments, reviews and chat (with [`archive.json`](docs/schema/archive-v2.schema.json) and `trash/` next to it);
- `refs/local-review/<review-id>` snapshots the working tree at each submitted review, for "since your last review" (your index and stash are untouched);
- `~/.local-review/worktrees.json` (or `$LOCAL_REVIEW_HOME`) lists the worktrees the server brings back after a restart.

Nothing in `.git`, and no secret-looking file, is ever listed, shown, previewed, downloaded or written, toggle or not, by path or through a symlink: `.env` and `.env.*` (not `.example` `.sample` `.template` `.dist`), `*.key` `*.pem` `*.p12` `*.pfx` `*.ppk` `*.keystore` `*.jks`, `id_rsa*` `id_dsa*` `id_ecdsa*` `id_ed25519*`, `.netrc` `_netrc` `.pypirc` `.git-credentials` `.htpasswd` `credentials.json`. A diff lists such files without their lines.

## Development

Go backend (`cmd/`, `internal/`); Svelte 5 + TypeScript UI in `web/`, built into `web/dist` (committed) and embedded in the binary.

```sh
make build         # the UI and ./local-review
make test          # go vet, Go tests, UI type check and unit tests, repository checks
make e2e           # Playwright end-to-end tests
make dev           # Go server + Vite with hot reload on http://127.0.0.1:5173/
scripts/smoke.sh   # the built binary through this README's commands, on the example repo
```

How this project is developed (agents, PRs, reviews): [`docs/dev/workflow.md`](docs/dev/workflow.md). Pushing a `v*` tag releases every platform with goreleaser.

## License

[MIT](LICENSE)
