# local-review

中文 / [English](README.md) / [日本語](README_jp.md)

在浏览器里像 GitHub PR 一样 review agent 写的改动：你留评论或在聊天里提问，agent 用命令行读取并回复。不用 push，一个二进制，运行时只需要 `git`。

[![CI](https://github.com/kouui/local-review/actions/workflows/ci.yml/badge.svg)](https://github.com/kouui/local-review/actions/workflows/ci.yml) [![Release](https://img.shields.io/github/v/release/kouui/local-review)](https://github.com/kouui/local-review/releases) [![Go](https://img.shields.io/github/go-mod/go-version/kouui/local-review)](go.mod) [![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

![diff 里 agent 已回复的 review 讨论，右侧聊天面板里是 agent 的回答和可一键发送的跟进问题](docs/ui.png)

## 为什么

agent 写代码的速度，远远超过你 review 的速度。常见的做法无非两种：在终端里翻 `git diff`，再把文件名、行号一个个敲进 agent 的 prompt；或者推一个 WIP 分支、开一个 PR，只为了用上 review 界面。**local-review** 给你 PR 的界面，却不用 push：哪里有问题就在哪里评论，agent 拿到的每条评论都带着文件、行号和代码。

## 快速上手

```sh
# 从 Releases 下载对应平台的二进制（Linux、macOS；Windows 尽力支持；amd64、arm64），
# 放进 PATH 里的目录，例如 /usr/local/bin（不想用 sudo，也可以放进已在 PATH 里的 ~/.local/bin）：
curl -fsSL https://github.com/kouui/local-review/releases/latest/download/local-review_linux_amd64.tar.gz | sudo tar xz -C /usr/local/bin local-review
# 或者用 Go 1.24+ 构建
go install github.com/kouui/local-review/cmd/local-review@latest
# 然后在 agent 干活的仓库或 worktree 里，打开 review 页面：
local-review serve --base main    # 不加 --base 时以 origin/HEAD 为基准
```

鼠标移到某一行，点 **+** 写评论（拖动可选多行）。点 **提交 review** 之前，评论都只是草稿；提交之后 agent 才看得到。讨论只有你能 **解决**。手边没有合适的仓库？`docs/example/make-example.sh /tmp/tipcalc` 会生成一个带 `feature/split-bill` 分支的示例仓库，直接拿来 review。

## 接入 agent

开始 review 时，在对话中把下面的说明发给 agent；`local-review prompt` 会打印这段说明。在能用 `!` 运行 shell 命令的 agent（例如 Claude Code）中，直接输入 `! local-review prompt`：命令的输出会进入对话，agent 就收到了这段说明。

```text
I review your changes in local-review, and only I resolve threads. Run `local-review watch --once`
in the background, not in the foreground (it would block you until I send something, or hit a timeout).
When it prints a line and exits, handle what it reports as below, then start it again in the background.
- a review or a reply: run `local-review list`, make the changes, and answer every comment with
  `local-review reply <id> -m "..."` (add --addressed when you changed the code).
- a chat message: run `local-review chat` and answer with `local-review chat -m "..."`.
```

说明是英文的，任何能跑 shell 命令的 agent 都能照做。它只在 review 时需要，所以在开始 review 时发给 agent，而不是让每次会话都加载它。想随时取用的话，可以自己把输出存成 skill：加上所用工具需要的头部，放进自己的 skills 目录、plugin 或 marketplace。

`local-review status --hook` 也可以用作 Claude Code 的 `UserPromptSubmit` hook，在你发的每条 prompt 里附带一条提醒，说明有什么在等 agent 处理；不推荐使用。

## 工作原理

1. **你** 在浏览器里评论并提交，或者在聊天里提问。这些都写进仓库 git 目录下的一个状态文件。
2. **agent** 按 `local-review prompt` 打印的说明，在后台运行 `local-review watch --once`，它一退出 agent 就知道有新内容，用 `local-review list` 或 `local-review chat` 读取，改代码，再用 `local-review reply` 或 `local-review chat -m` 回复，然后重新启动 watch。watch 启动时如果已有待处理的内容，会立即报告。
3. **页面** 几秒内就显示出回复。你可以解决讨论，也可以继续回复，把它打回给 agent。

## 功能

- **想看的 diff 都有**：分支对比基准（含未提交和未跟踪的文件）、逐个提交、只看未提交的改动、**自上次 review 以来**、和任意提交比较，或一组分支栈（`stack.conf`）。支持并排显示、隐藏空白，文件按代码 / 测试 / 资源 / 项目分组。
- **评论可以落在单行、多行、整个文件、一段文字或一个 HTML 元素上。** 代码改了，评论跟着走；代码删了，评论标为过期。
- **和 agent 聊这次改动**，可以引用代码。agent 能给出跟进问题，你一键发送；页面上还能看到当前有没有 agent 在 watch。
- **快照视图**：浏览工作区或任意提交的文件，带语法高亮；**HTML 渲染预览** 里点选元素或选中文字就能评论。图片（PNG、JPG、GIF、WebP、SVG 等）直接显示，默认适应宽度，点击看原始尺寸。勾选 **被忽略的文件**（默认关闭，按仓库记住）后，git 忽略的文件也会以浅色列出，可以查看、评论和编辑；`node_modules` 这类被忽略的文件夹展开时才读取。它们不会出现在 diff 里。在文件树里右键文件或文件夹可以下载（文件夹打包成 zip，内容就是文件树列出的那些），工作区和历史提交都可以。
- **就地编辑**：纯文本编辑器和文件操作（新建、重命名/移动、复制、删除到可恢复的回收站）。编辑、重命名之后评论照样跟着走。
- **多个 worktree，一个服务器**：在每个 worktree 里运行 `local-review serve`；第一个启动服务器（端口 7400），其余的挂到它上面，在切换器里随时切换。
- 深色模式（跟随系统）、中英日三种语言的界面（跟随浏览器语言）、快捷键（`r` 刷新，`[` `]` 切换提交，`f` 文件列表，`s` 并排，`c` 聊天）。窗口较窄时（1024px 以上都好用）聊天栏浮在 diff 上面，不挤压 diff；窄于 960px 时文件树也是如此。

| 直接在渲染出的页面上评论 | 不离开 review 就能改文件 |
|---|---|
| ![HTML 预览：页面上的元素评论和文字评论](docs/html-preview.png) | ![编辑器：未保存的修改，以及文件树的右键菜单](docs/editor.png) |

## 命令行

| 命令 | 作用 |
|---|---|
| `local-review serve --base main --no-open` | 为当前 worktree 提供 review 页面（`serve` 是默认命令） |
| `local-review watch --once` | 先打印正在等待处理的内容，之后每有新的 review 提交、回复或聊天消息就打印一行（`--once`：报告一次就退出；agent 在后台运行它，处理完再重新启动） |
| `local-review prompt` | 以纯文本打印开始 review 时要发给 agent 的说明 |
| `local-review list --all --json` | 以 Markdown 或 JSON（[schema](docs/schema/comments-v2.schema.json)）列出未处理的评论；`--all` 连已回复的也列出；`--archived`：`clean` 归档的内容 |
| `local-review reply <id> --addressed -m "Fixed"` | 回复评论；`--addressed`：已改代码；不带 `-m` 时从 stdin 读 |
| `local-review chat -m "..." --suggest "Add a test"` | 回答聊天（`-m -` 从 stdin 读）；不带 `-m` 时打印聊天记录；`--working`：表示正在处理 |
| `local-review status --hook` | 各类评论的数量；加 `--hook` 时只在有待处理内容时输出提醒 |
| `local-review worktrees` | 服务器正在提供的 worktree；`local-review detach` 停止提供当前这个 |
| `local-review clean --dry-run` | 归档已解决的讨论和已回答的聊天（未回答的消息保留）、删掉旧快照、停止提供；`--all --force` 丢弃全部 |

## 代码只留在本地

服务器只监听 127.0.0.1，不发出任何外部请求。不会提交任何东西，也不会 push：

- `<git-dir>/local-review/state.json`：一个 worktree 的评论、review 和聊天（旁边还有 [`archive.json`](docs/schema/archive-v2.schema.json) 和 `trash/`）；
- `refs/local-review/<review-id>`：每次提交 review 时工作区的快照，用于“自上次 review 以来”（不会动你的 index 和 stash）；
- `~/.local-review/worktrees.json`（或 `$LOCAL_REVIEW_HOME`）：服务器重启后要重新提供的 worktree 列表。

`.git` 里的内容和看起来含有密钥的文件，无论开关如何、直接输入路径还是经由符号链接，都不会被列出、显示、预览、下载或写入：`.env` 和 `.env.*`（`.example` `.sample` `.template` `.dist` 除外）、`*.key` `*.pem` `*.p12` `*.pfx` `*.ppk` `*.keystore` `*.jks`、`id_rsa*` `id_dsa*` `id_ecdsa*` `id_ed25519*`、`.netrc` `_netrc` `.pypirc` `.git-credentials` `.htpasswd` `credentials.json`。diff 只列出这类文件，不显示内容。

## 开发

后端是 Go（`cmd/`、`internal/`）；界面是 `web/` 里的 Svelte 5 + TypeScript，构建到 `web/dist`（已提交）并嵌入二进制。

```sh
make build         # 构建界面和 ./local-review
make test          # go vet、Go 测试、界面类型检查和单元测试、仓库检查
make e2e           # Playwright 端到端测试
make dev           # Go 服务器 + Vite 热更新，打开 http://127.0.0.1:5173/
scripts/smoke.sh   # 用构建出的二进制在示例仓库上跑一遍 README 里的命令
```

开发的工作方式（agent 分工、PR、review）见 [`docs/dev/workflow.md`](docs/dev/workflow.md)。推送 `v*` tag 后，goreleaser 会发布所有平台的二进制。

## 许可证

[MIT](LICENSE)
