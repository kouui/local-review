# local-review

Local, GitHub-style review for agent-written changes. You review in a browser and leave line comments, or chat with the agent in a side panel; the agent reads them and replies from the CLI. No push required. One self-contained binary.

![local-review UI: a review thread with the agent's reply inline in a syntax-highlighted diff, with the file list split into code, tests, resources and project files](docs/screenshot.png)

![The same review side by side: old file on the left, new on the right](docs/side-by-side.png)

## Install

local-review is a single Go binary with the UI built in; it needs only `git` at run time. Build it with Go 1.24 or later:

```sh
git clone git@github.com:kouui/local-review.git ~/tools/local-review
cd ~/tools/local-review && go build -o ~/.local/bin/local-review ./cmd/local-review   # anywhere on PATH
```

(or `go install github.com/kouui/local-review/cmd/local-review@latest`). The Python version, `local_review.py`, is still in the repository until it is removed, but it no longer reads the review state this version writes (see [Storage](#storage)): don't use both on one worktree.

## Use

```sh
local-review                    # in any repo/worktree: opens the UI (branch vs origin/HEAD)
local-review serve --base main  # choose the base
local-review serve --mode working
```

Then point your agent at the CLI: it reads comments with `local-review list`, answers with `local-review reply`, and can wait for your next review with `local-review watch` (see [Watching](#watching)).

### Try it on an example
`docs/example/make-example.sh <dir>` builds a small Kotlin repo with a `feature/split-bill` branch that touches code, tests, resources and project files:

```sh
docs/example/make-example.sh /tmp/tipcalc
cd /tmp/tipcalc && local-review serve --base main
```

The screenshots above are that repo, with a submitted review and agent replies seeded. `node docs/screenshots.mjs [path to Chrome]` regenerates them (builds the binary, drives headless Chrome, no packages).

### Snapshot and Diff
The header switches between two displays:

- **Diff** (the default): review the changes, with comments, in one of the views below.
- **Snapshot**: browse the files of the working tree (as it is now, untracked files included) or of any commit, branch or tag, with syntax highlighting. Pick a recent branch, tag or commit from the **Revision** box, or type any revision. Binary files and files over 2 MB are listed but not shown. A commit's files are read-only; the working tree's can be changed (see below).

Comment in the Snapshot view as in the diff: hover a line and click **+**, drag across lines or shift-click for a range, and choose **Add review comment** or **Ask in chat**. **Comment on file** (above the file) comments on the whole file, which works for any file, binary or not. So you can comment on files the diff doesn't show. A comment on the working tree shows in both displays: in the Snapshot view on its line, and in the diff on the new side (or under **Comments not shown in this diff** when that file isn't in the view). A comment on a commit's file stays on that commit (see [Anchoring](#anchoring)).

![Snapshot: the working tree's files in a tree on the left, one file shown read-only on the right](docs/snapshot.png)

**Files and the editor** (the working tree only; a commit's snapshot and the Diff view offer neither):

- Right-click the file tree for **New file**, **New folder**, **Rename or move** (F2; type a path in another folder to move), **Copy** and **Paste** (Ctrl/⌘+C and V; a taken name becomes `name (copy).ext`) and **Delete** (Del, after a confirmation). Drag a file or folder onto a folder to move it. Deleted files go to the **Trash** (above the tree), where they can be restored; `local-review clean` empties it.
- **Edit** opens the file shown in a plain-text editor with line numbers (no highlighting); Ctrl/⌘+S saves. Unsaved edits are marked, and the browser asks before the page is left. If the file changed on disk since it was opened (the agent edited it), saving asks whether to **reload** it or **overwrite** it. Files over 2 MB, binary files, and text that isn't UTF-8 or mixes line endings are read-only.
- Comments follow: a save moves them to where their text is now, a rename or move takes them to the new path (`list` shows it), and a deleted file's comments are outdated until it is restored.
- When files change on disk (the agent, another editor), the tree and the open file say so, with a button to read them again.

Every path is checked by the server: it must stay inside the worktree once cleaned and once symlinks are resolved, and nothing in `.git` can be touched; deleting or moving a symlink moves the link, never what it points to.

**HTML preview.** An `.html` / `.htm` file in the Snapshot view is shown **rendered** (switch to **Source** for its code), with its threads as numbered cards beside the page:

- **Pick element**: the element under the mouse is outlined; click one to comment on it, and step to its **parent** or **child** before you add the comment. **Select text**: select some text on the page and click the **Comment** button that appears. Both go through the same draft → Submit flow (or **Ask in chat**).
- Comments are drawn on the page with their number; click a card to scroll to its place on the page, or a number on the page to find its card. In **Source**, the same threads are shown, an element's under the lines of the element.
- **Page JS** (on by default) runs the page's own scripts; turned off, a CSP lets only the annotation script run. A picked element is saved on the element of the file with its tag and text, wherever the page's scripts (or an edit since) have put it; one the file doesn't have as written (a script made it or changed its text) is refused: pick it again with Page JS off.
- An older revision's page is a read-only preview.

The page comes from a second server on another loopback port (its own origin), which serves only the worktree's files (or a commit's) with their real types, so a page's CSS, images and scripts load by relative path. It has no API, refuses paths and symlinks that leave the worktree, and doesn't serve git-ignored files or `.git`; the review server sends no CORS headers, so the page can't reach the review API. The UI and the page's annotation script talk with `postMessage`, each checking the other's origin.

### Views
- **All commits vs base**: merge-base(base, HEAD) → working tree. The final result, including uncommitted and untracked files.
- **One commit at a time**: each commit the branch adds to the base, oldest first, against its parent. Step with the ‹ › buttons or the `[` and `]` keys. Committed content only, so uncommitted and untracked files don't appear.
- **Uncommitted changes**: HEAD → working tree.
- **Since my last review**: snapshot taken when you last clicked Submit → working tree. Use this to check what the agent changed.
- **Stack**: one branch of a stacked-PR series against the branch below it, matching what its PR will show. Appears when a `stack.conf` is at the repo root, and is the default when that stack includes the checked-out branch.
- **Compare with a commit**: any commit, branch or tag → working tree (uncommitted and untracked files included). Type the revision or pick a recent one.

### Stacks
`stack.conf` uses the `push-stack` format (the stacked-PR operator tool): `key = value` settings and `tier | branch | title` rows in stack order. Each branch's parent is the row above; the first row's parent is `trunk`.

```
trunk = develop
A | story/PROJ-1-types  | Neutral types
B | story/PROJ-2-wiring | Wire it up behind a flag
```

Pick the branch from the **Branch** menu. The checked-out branch is reviewed with its working tree (uncommitted edits included); the others are reviewed as committed. Comments remember their branch, anchor to that branch's code, and only show while that branch is selected. `local-review list` prefixes them with `[branch]`, and `list --branch <b>` filters to one. Use `serve --stack FILE` for a config elsewhere.

**Side by side** (header, or `s`) shows the old file on the left and the new on the right instead of one column; changed lines pair up row by row. Comments work the same in both layouts: the **+** on each half comments on that side. The file list is resizable: drag its right edge, double-click it to reset. Both are remembered across repos.

**Hide whitespace** (header) diffs with `git diff -w`, so re-indents don't bury the real change; each file's header also has its own **Hide/Show whitespace** button that overrides it for that file. Line numbers don't change, so comments stay anchored.

### Code, tests, resources and project files
Files are split by kind: **Code**, then **Tests**, **Resources** and **Project**, each under its own heading with its own totals in the sidebar (hover or focus the header totals for the same split). The sidebar's filter (**All / Code / Tests / Resources / Project**, showing only the kinds the view has) narrows both the tree and the diff. `local-review list` marks comments on those files with `· test`, `· resource` or `· project`.

![The header totals popover: files and lines changed per kind](docs/totals.png)

Kinds are guessed from the path:
- **Tests**: test folders (`test/`, `tests/`, `__tests__/`, `spec/`, and Gradle/Android/KMP source sets such as `src/test`, `src/androidTest`, `src/androidUnitTest`, `src/commonTest`, `src/testProdDebug`, Xcode `AppTests/` and `AppUITests/`) or test file names (`FooTest.kt`, `FooTests.swift`, `test_foo.py`, `foo_test.go`, `foo.spec.ts`, ...). A test's fixtures and resources count as tests.
- **Project**: how the code is built, configured and shipped.
  - Kotlin/Android: Gradle scripts and `gradle/`, `build-logic/`, version catalogs, `AndroidManifest.xml`, ProGuard rules, `local.properties`, `google-services.json`, lint baselines, baseline profiles.
  - Python: `pyproject.toml`, `setup.*`, requirements and lockfiles, tool configs (`ruff.toml`, `mypy.ini`, `pytest.ini`, `.flake8`, `.pre-commit-config.yaml`, `noxfile.py`, `MANIFEST.in`).
  - Swift/iOS: Xcode projects and schemes, `.xcconfig`, entitlements, `Info.plist`, `GoogleService-Info.plist`, privacy manifests, `Package.swift`/`.resolved`, CocoaPods, fastlane, Xcode Cloud `ci_scripts/`.
  - Everywhere: CI config (`.github/`, ...), `scripts/`, `.gitignore`, `.editorconfig` and linter configs.
- **Resources**: folders named `res/`, `resources/`, `assets/`, `static/`, `templates/`, `data/`, `fonts/`, `images/`, `sounds/`, `locale(s)/`, `i18n/`, `Preview Content/`, asset catalogs and `.lproj` folders (any case), plus images, fonts, audio, `.strings`/`.xcstrings`, storyboards, XIBs and other plists anywhere. Source files in a resource folder (`data/Repository.kt`, `templates/__init__.py`) stay code.

Override per repo with git config. Each value is one or more globs, matched against the whole path, or against the file name when the glob has no `/`. Overrides win, in this order: `code`, `notTests`, `tests`, `project`, `resources` (`notTests` only stops a file being a test; it's then guessed as one of the others):

```sh
git config --add local-review.tests '*PreviewData.kt'
git config --add local-review.notTests 'app/src/testing/RealThing.kt'
git config --add local-review.project 'scripts/*'
git config --add local-review.resources '*.json'
git config --add local-review.code 'app/src/main/res/raw/rules.js'
```

### Review flow
1. Hover a line and click **+** to write a comment. Comments stay **drafts** (invisible to the agent) until you click **Submit review**. For anything general, use the [chat](#chat) instead.
2. The agent runs `local-review list`, makes changes, and runs `local-review reply <id> [--addressed] -m "..."`.
3. The UI polls, so replies show up live. Replying yourself reopens the thread. Only you **Resolve**.

Statuses: `draft` → `open` → `replied` (agent answered) / `addressed` (agent changed code) → `resolved`.

`local-review list` names where each comment is: `path:12-15` (lines, where they are now), `path (file)` (the whole file), `path "quote…"` (a text quote), `index.html body > main > p.lead "its text…"` (an element of a page, by its CSS path now), followed by `@<commit>` for a comment on a commit's file. `list --json` gives each comment's `target` and `selector` as well; its format is described by the JSON Schema [`docs/schema/comments-v2.schema.json`](docs/schema/comments-v2.schema.json).

### Chat
**Chat** (header, or `c`) opens a panel on the right for talking to the agent about the changes. It replaces general (file-less) review comments: messages go to the agent as soon as you send them, with no draft or Submit step, and nothing needs resolving. ↩ sends, ⇧↩ adds a line.

![The chat panel with Agent watching: a question about a range of lines, answered with a table and two follow-ups to click; the worktree switcher is at the top left](docs/chat.png)

- **About specific lines:** start a comment on a line or range as usual and choose **Ask in chat**. The message carries an `@file:lines` reference, anchored like a comment, so it follows the code as it moves. Click the reference to jump to those lines.
- **Follow-ups:** the agent can offer suggested replies; click one to send it.
- **Make a review comment:** turns a chat message about lines into a draft comment on them, when it's something to track and resolve.
- **Is anyone listening?** The panel shows **Agent watching** while an agent runs `local-review watch`, **Agent working** once it has picked up your message, and **No agent watching** otherwise (messages are kept either way).

The page checks for changes every second (a cheap stat of the state file), so answers appear on their own. How fast they arrive depends on the agent: it answers when its watcher wakes it and it finishes a turn.

Agent side:

```sh
local-review chat                                    # the conversation; unanswered messages are marked
local-review chat --working                          # show the reviewer you're on it (watch does this for you)
local-review chat -m "..." --suggest "Do X" --suggest "Leave it"   # answer, with follow-ups
local-review chat -m - < answer.md                   # a longer answer from stdin
```

Markdown renders in chat and comments: code blocks (highlighted), tables, lists, quotes, links.

### Language
The interface is in Chinese by default; the **中文 / English** switch in the header changes it, and the choice is remembered in the browser. Code, paths, commit messages and comments are shown as they are.

Keyboard: `r` refreshes, `[` and `]` step through commits, `f` shows or hides the file list, `s` toggles side by side, `c` opens the chat; Ctrl/⌘+Enter sends a comment or reply, Escape cancels it.

### Anchoring
Each comment has a **target**, the file and revision it's on (`worktree`, or a commit for a comment on a commit's file or a diff's old side), and a **selector**, what part of the file:

- **Lines** (`lines`): stores its lines' text plus 3 lines of context either side. When the file changes, the comment follows its lines to the new position. If the lines themselves changed, the comment is marked **outdated** and shows its original context.
- **Whole file** (`file`): never outdated while the file exists; outdated once it's deleted.
- **Text quote** (`text-quote`): an exact piece of text, which may span lines, with the text just before and after it. It's found again by exact match; when the text appears several times, the surrounding text and then the nearest to its old position decide. If the text is gone, the comment is outdated and shows the quote. Text selected in the HTML preview is stored as the quote of its source (markup and character references included).
- **HTML element** (`html-element`): an element of a rendered page: its CSS path (by `#id` when unique, else tag with a class or `:nth-of-type`), tag, text, and a quote of the start of its text. The server finds it again (so `list` needs no browser): by its path while the element there has the same tag and text; else by its tag and text (it moved, or its attributes changed); else, when its text changed, by that quote; otherwise it's outdated. Its lines are those of the element in the source.

A commit's files never change, so comments on a commit never move or go outdated; `list` marks them `@<commit>`. Each display places comments against the exact content it shows (the server's `/api/anchors` for the Snapshot view), so a comment is never drawn on lines it wasn't made on.

## Storage
- `<git-dir>/local-review/state.json`: comments, reviews and the chat; per worktree, never committed. This is format 2 (comments with a target and a selector). A format 1 file, from earlier versions or the Python version, is read as it is and converted on the first change, after it is copied to `state.v1.bak.json` (an existing copy is never overwritten); `archive.json` likewise, to `archive.v1.bak.json`. A state file in a newer format is refused, with a message to update local-review.
- `<git-dir>/local-review/watch.heartbeat`: touched every second by a running `watch`.
- `<git-dir>/local-review/trash/<id>/`: a file or folder deleted in the Snapshot view (`entry`) and where it was (`meta.json`), until it is restored or `clean` empties the trash.
- `refs/local-review/<review-id>`: the working-tree snapshot for each submitted review, used by "Since last review". Snapshots are built from a throwaway index, so your real index and stash are never touched.

## Cleanup
Snapshots from every review are kept for the whole session. When the work is finished (usually the agent does this when you say so):

```sh
local-review clean            # archive resolved threads to archive.json; keep only the latest snapshot; empty the trash
local-review clean --dry-run  # show what would be removed
local-review clean --all      # discard this worktree's whole review (refuses with draft/open comments unless --force)
```

Snapshots that no worktree refers to anymore (e.g. the worktree was deleted) are pruned automatically each time `local-review` starts, once they're over an hour old. `clean` prunes them too. `state.json` and `archive.json` live in the worktree's git dir, so `git worktree remove` deletes them.

## Watching
**Several worktrees, one server.** Run `local-review serve` in each worktree. The first starts the server (on `--port`, default 7400); the others find it on that port and attach to it, and each opens at `/w/<worktree>/`. If another program holds the port, `serve` says so and exits; pass `--port` to use another. A switcher next to the title jumps between them (the branch, with the worktree name on hover). Comments, chat and watchers stay per worktree, in each repo's git dir. The server remembers what was attached (`~/.local-review/worktrees.json`, or `$LOCAL_REVIEW_HOME`), so a restart serves them all again; `local-review detach` stops serving the current worktree (and `local-review clean`, which you run when the work is done, does it too), and `local-review worktrees` lists them. Stopping the server stops every review, though the comments are kept.

![The worktree switcher at the top of the file tree, listing two worktrees on one server](docs/worktrees.png)

`local-review watch` prints one line each time a review is submitted, you reply in a thread, or you send a chat message (replies and chat post immediately, without Submit). While it runs it keeps a heartbeat file in the state directory, which is how the chat panel knows an agent is watching; when it reports a chat message it marks the chat as being worked on. It keeps running and prints each event once, so an agent that can stream a command's output (Claude Code's Monitor tool, which expires after at most 30 minutes and must be started again) gets one notification per event with nothing to re-arm. `--once` exits after the first event, for an agent that can only wait for a command to finish: it runs `watch --once` in the background, addresses the review when it exits, then starts it again.

## Hook (optional)
`local-review status --hook` prints a one-line reminder only when comments are open or chat messages are unanswered, and prints nothing outside a git repo. It's suitable for a Claude Code `UserPromptSubmit` hook.

## Syntax highlighting
Uses highlight.js 11.12.0 (BSD-3-Clause; its license is served at `/assets/highlight.js-LICENSE.txt`), bundled into the UI and embedded in the binary, so it works offline. Each hunk is highlighted as one block, so multi-line comments and strings render correctly. A hunk that starts partway through a block comment can be mis-highlighted; set **Context** to "Full file" to fix that.

## Tests

```sh
go vet ./... && go test ./...   # the Go version
npm --prefix web ci             # once: the UI's dependencies
npm --prefix web run check      # the UI's types (svelte-check)
npm --prefix web test           # the UI's logic: highlighting, markdown, diff rows, i18n, and list --json
                                #   against its JSON Schema (vitest)
npm --prefix web run e2e        # end to end in Chromium against the real binary (Playwright;
                                #   first: npx --prefix web playwright install chromium)
python3 test_local_review.py    # the Python version (until it is removed)
scripts/smoke.sh                # the built binary, run from outside the repo with no Node, serves the UI on :7400
```

`make test` runs the Go and UI unit tests and type checks; `make e2e` the end-to-end tests.

## Developing the UI
The UI is a Svelte 5 + TypeScript app in `web/`, built with Vite into `web/dist`, which is committed and embedded in the binary (so `go build` needs no Node). After changing `web/src`, run `make build` (installs the dependencies, rebuilds `web/dist`, builds `./local-review`) and commit `web/dist` with the change; CI fails if it is out of date.

`make dev` runs the Go server on this repo (`DEV_REPO=...` for another, `DEV_PORT=...` for another port) and Vite on http://127.0.0.1:5173/, which reloads on every change and sends the API calls to the Go server.
