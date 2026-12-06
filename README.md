# local-review

在浏览器里像 GitHub PR 一样 review agent 写的改动：你留评论或在聊天里提问，agent 用命令行读取并回复。不用 push，一个二进制，运行时只需要 `git`。

![主界面：diff 中的评论和 agent 的回复，右侧是聊天](docs/ui.png)

## 安装

- 从 [Releases](https://github.com/kouui/local-review/releases) 下载对应平台的二进制（Linux / macOS，amd64 / arm64；Windows 尽力支持），放到 `PATH` 里；
- 或用 Go 1.24+：`go install github.com/kouui/local-review/cmd/local-review@latest`；
- 或从源码：`git clone` 后 `make build`，得到 `./local-review`。

`local-review version` 显示版本。

## 使用

在任意仓库或 worktree 里启动，浏览器会打开 review 页面：

```sh
local-review serve --base main    # 不加 --base 时以 origin/HEAD 为基准
```

1. 鼠标移到某一行点 **+** 写评论（拖动可选多行）。评论先是草稿，点 **提交 review** 后 agent 才看得到。
2. agent 用命令行读评论、改代码、回复；页面会自动刷新显示回复。只有你能 **解决** 一个讨论。
3. 一般性的问题用 **聊天**（快捷键 `c`）：消息立即发给 agent，不需要提交。

agent 端：

```sh
local-review watch                         # 每有 review 提交、回复或聊天消息就打印一行（--once：收到一个就退出）
local-review list                          # 未处理的评论（--json 机器可读，--all 含已回复/已解决）
local-review reply <id> --addressed -m "已修改"  # 回复评论；--addressed 表示已改代码，不带 -m 时从 stdin 读
local-review chat                          # 读聊天，未回答的会标出
local-review chat -m "回答" --suggest "跟进 1" --suggest "跟进 2"  # 回答，并给出可一键发送的跟进
local-review chat -m - < answer.md         # 较长的回答从 stdin 读
local-review chat --working                # 告诉对方 agent 正在处理（watch 会自动做）
local-review status --hook                 # 有未处理评论时打印一行提醒，适合放进 Claude Code 的 hook
```

工作结束后：

```sh
local-review clean --dry-run    # 先看看会清理什么
local-review clean              # 归档已解决的讨论，只留最新的快照，清空回收站，停止服务这个 worktree
local-review clean --all        # 丢弃这个 worktree 的整个 review（有草稿/待处理评论时需要 --force）
```

**多个 worktree 共用一个服务器**：在每个 worktree 里 `local-review serve`，第一个启动服务器（`--port`，默认 7400），其余的挂到它上面，页面左上角可切换。`local-review worktrees` 列出它们。

**试一试**：`docs/example/make-example.sh /tmp/tipcalc` 生成一个示例仓库（一个 Kotlin 小项目和 `feature/split-bill` 分支），然后 `cd /tmp/tipcalc && local-review serve --base main`。

## 主要功能

**Diff 和快照。** Diff 视图有几种比较方式：所有提交 vs 基准分支（含未提交和未跟踪的文件）、逐个提交、未提交的改动、自上次 review 以来、和任意提交比较，以及 `stack.conf`（push-stack 格式）定义的分支栈。支持并排显示（`s`）、隐藏空白、按代码/测试/资源/项目分类（可在 git config 的 `local-review.tests`、`local-review.resources` 等里用 glob 覆盖）。快照视图浏览工作区或任意提交的文件，带语法高亮。

**评论。** 评论可以针对行、整个文件、一段文字或 HTML 元素。文件改动后评论会跟着内容移动；内容没了就标为过期。提交过的文件上的评论固定在那个提交上。状态：草稿 → 待处理 → agent 已回复 / 已处理 → 已解决。`list --json` 的格式见 [`docs/schema/comments-v2.schema.json`](docs/schema/comments-v2.schema.json)。

**HTML 预览评论。** 快照里的 `.html` 文件会渲染出来：**选元素** 点选页面上的元素评论（可以切到父/子元素），**选文字** 选中一段文字评论。评论编号显示在页面上和旁边的卡片里。页面在单独的端口上提供，只能访问 worktree 里的文件；**页面 JS** 可以关掉页面自己的脚本。

![HTML 预览：页面上的元素和文字评论，旁边是讨论卡片](docs/html-preview.png)

**文件操作和编辑器。** 在工作区快照里，右键文件树可以新建、重命名/移动、复制、粘贴、删除（删除的文件进 **回收站**，可恢复）；**编辑** 打开纯文本编辑器，Ctrl/⌘+S 保存。文件在磁盘上被改过时保存会询问重新加载还是覆盖。保存、移动后评论会跟着走。所有路径都限制在 worktree 内，`.git` 不可改。

![编辑器：未保存的修改，以及文件树的右键菜单](docs/editor.png)

界面默认中文，右上角可切换 English。快捷键：`r` 刷新，`[` `]` 切换提交，`f` 文件列表，`s` 并排，`c` 聊天。

## 数据存在哪里

- `<git-dir>/local-review/state.json`：评论、review 和聊天，每个 worktree 一份，不会被提交。旧格式（1）的文件会在第一次修改时自动转换，并备份为 `state.v1.bak.json`。
- `<git-dir>/local-review/archive.json`：`clean` 归档的讨论；`trash/`：回收站；`watch.heartbeat`：`watch` 运行时的心跳。
- `refs/local-review/<review-id>`：每次提交 review 时工作区的快照（用于“自上次 review 以来”），不会动你的 index 和 stash。
- `~/.local-review/worktrees.json`（或 `$LOCAL_REVIEW_HOME`）：服务器挂载过的 worktree，重启后会重新提供。

## 开发和测试

后端是 Go（`cmd/`、`internal/`），界面是 `web/` 里的 Svelte 5 + TypeScript，构建到 `web/dist` 并嵌入二进制。`web/dist` 要提交，CI 会检查它是否和源码一致。

```sh
make build         # 安装 web 依赖，构建界面和 ./local-review
make test          # go vet、Go 测试、界面类型检查和单元测试、仓库检查
make e2e           # Playwright 端到端测试（先 npx --prefix web playwright install chromium）
make dev           # Go 服务器 + Vite 热更新，打开 http://127.0.0.1:5173/
make screenshots   # 重新生成 docs/ 里的截图
scripts/smoke.sh   # 按上面“使用”一节，用构建出的二进制在示例仓库上跑一遍
```

开发的工作方式（agent 分工、PR 和 review 的处理流程）见 [`docs/dev/workflow.md`](docs/dev/workflow.md)。

发布：推送 `v*` tag 后，GitHub Actions 用 goreleaser 构建各平台的二进制并发布到 Releases。
