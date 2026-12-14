# local-review

[中文](README_cn.md) / [English](README.md) / 日本語

エージェントが書いた変更を、GitHub のプルリクエストのようにブラウザーでレビューできます。あなたがコメントを残したりチャットで質問したりすると、エージェントはコマンドラインからそれを読んで返信します。push は不要、バイナリ 1 つで、実行時に必要なのは `git` だけです。

[![CI](https://github.com/kouui/local-review/actions/workflows/ci.yml/badge.svg)](https://github.com/kouui/local-review/actions/workflows/ci.yml) [![Release](https://img.shields.io/github/v/release/kouui/local-review)](https://github.com/kouui/local-review/releases) [![Go](https://img.shields.io/github/go-mod/go-version/kouui/local-review)](go.mod) [![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

![エージェントが返信したレビュースレッドのある差分と、回答とワンクリックで送れるフォローアップが並ぶチャットパネル（画面は中国語表示。UI はブラウザーの言語に合わせて日本語でも表示されます）](docs/ui.png)

## なぜ local-review か

エージェントがコードを書く速さに、人のレビューは追いつきません。よくあるのは、ターミナルで `git diff` をスクロールしながらファイル名や行番号をエージェントへのプロンプトに打ち直すか、レビュー画面を使うためだけに WIP ブランチを push してプルリクエストを作るかです。**local-review** なら push せずにプルリクエストと同じ画面が使えます。問題の箇所にその場でコメントすれば、エージェントにはファイル・行番号・コードと一緒に届きます。

## クイックスタート

```sh
# Releases から自分のプラットフォーム用のバイナリ（Linux、macOS。Windows はベストエフォート。amd64、arm64）を
# PATH の通ったディレクトリに入れます。例: /usr/local/bin（sudo なしなら、PATH に入っている ~/.local/bin）
curl -fsSL https://github.com/kouui/local-review/releases/latest/download/local-review_linux_amd64.tar.gz | sudo tar xz -C /usr/local/bin local-review
# または Go 1.24 以上でビルド
go install github.com/kouui/local-review/cmd/local-review@latest
# エージェントが作業しているリポジトリかワークツリーで、レビューページを開きます:
local-review serve --base main    # --base を省略すると origin/HEAD がベースになります
```

行にマウスを乗せて **+** をクリックするとコメントできます（ドラッグで複数行）。コメントは **レビューを送信** するまで下書きのままで、送信して初めてエージェントに見えます。スレッドを解決できるのはあなただけです。手頃なリポジトリがなければ、`docs/example/make-example.sh /tmp/tipcalc` で `feature/split-bill` ブランチ付きのサンプルリポジトリを作れます。

## エージェントとつなぐ

レビューを始めるときに、次の指示を会話でエージェントに渡します。`local-review prompt` がこの指示を出力します。`!` の後に入力したシェルコマンドを実行できるエージェント（Claude Code など）では、`! local-review prompt` と入力すると、その出力が会話に入り、エージェントに指示が渡ります。

```text
I review your changes in local-review, and only I resolve threads. Run `local-review watch --once`
in the background, not in the foreground (it would block you until I send something, or hit a timeout).
When it prints a line and exits, handle what it reports as below, then start it again in the background.
- a review or a reply: run `local-review list`, make the changes, and answer every comment with
  `local-review reply <id> -m "..."` (add --addressed when you changed the code).
- a chat message: run `local-review chat` and answer with `local-review chat -m "..."`.
```

指示は英語で、シェルコマンドを実行できるエージェントなら何でも従えます。必要なのはレビューの間だけなので、毎回のセッションで読み込ませるのではなく、レビューを始めるときに渡します。手元に置いておきたければ、出力を自分で skill として保存できます（使っているツールが必要とするヘッダーを付けて、自分の skills ディレクトリー、plugin、marketplace に置く）。

`local-review status --hook` は Claude Code の `UserPromptSubmit` フックとして使うこともでき、送るプロンプトのたびに待っているもののリマインダーが付きますが、おすすめはしません。

## 仕組み

1. **あなた** がブラウザーでコメントして送信するか、チャットで質問します。内容はすべて、リポジトリの git ディレクトリにある状態ファイルに保存されます。
2. **エージェント** は `local-review prompt` の指示に従ってバックグラウンドで `local-review watch --once` を動かし、それが終了すると気付いて、`local-review list` か `local-review chat` で読んでコードを編集し、`local-review reply` か `local-review chat -m` で答えてから、watch を起動し直します。起動時にすでに待っているものがあれば、watch はすぐに報告します。
3. **ページ** には数秒で回答が表示されます。スレッドを解決するか、返信してエージェントに差し戻します。

## 機能

- **必要な差分はすべて**: ブランチとベースの比較（未コミット・未追跡のファイルを含む）、コミットごと、未コミットの変更だけ、**前回のレビュー以降**、任意のコミットとの比較、ブランチのスタック（`stack.conf`）。左右に並べた表示、空白の変更を隠す表示、コード / テスト / リソース / プロジェクト別のファイル分類。
- **行、範囲、ファイル全体、テキスト、HTML 要素にコメント。** コードが変わればコメントも一緒に移動し、コードがなくなれば「古い」と表示されます。
- **変更についてエージェントとチャット**（コードの引用も可能）。エージェントはワンクリックで送れるフォローアップを提案でき、エージェントが watch しているかどうかもページに表示されます。
- **スナップショット表示**: 作業ツリーや任意のコミットのファイルをシンタックスハイライト付きで閲覧。**HTML のレンダリングプレビュー** では、要素を選んだりテキストを選択したりしてコメントできます。画像（PNG、JPG、GIF、WebP、SVG など）はそのまま表示され、幅に合わせて縮小し、クリックで原寸表示。**無視されたファイル**（既定はオフ、リポジトリごとに記憶）をオンにすると、git が無視するファイルも薄い色で並び、閲覧・コメント・編集ができます。`node_modules` のような無視されたフォルダーは開いたときに読み込みます。diff には出ません。ファイルツリーでファイルやフォルダーを右クリックするとダウンロードできます（フォルダーはツリーに並ぶ内容の zip）。作業ツリーでも過去のコミットでも使えます。
- **その場で編集**: プレーンテキストのエディターとファイル操作（新規作成、名前の変更・移動、コピー、復元できるゴミ箱への削除）。編集や名前の変更をしてもコメントは追従します。
- **複数のワークツリーを 1 つのサーバーで**: 各ワークツリーで `local-review serve` を実行すると、最初の 1 つがサーバー（ポート 7400）を起動し、残りはそこに加わって切り替えメニューに並びます。
- ダークモード（システム設定に追従）、中国語・英語・日本語の UI（ブラウザーの言語に追従）、ショートカット（`r` 更新、`[` `]` コミット移動、`f` ファイル、`s` 左右表示、`c` チャット）。狭いウィンドウ（1024px 以上で快適）ではチャットが diff を狭めずにその上に開き、960px 未満ではファイルツリーも同様です。

| 表示したページに直接コメント | レビューを離れずにファイルを編集 |
|---|---|
| ![HTML プレビュー: 要素へのコメントとテキストへのコメント](docs/html-preview.png) | ![未保存の変更があるエディターと、ファイルツリーのメニュー](docs/editor.png) |

## CLI

| コマンド | 内容 |
|---|---|
| `local-review serve --base main --no-open` | このワークツリーのレビューページを提供（`serve` がデフォルトのコマンド） |
| `local-review watch --once` | 待っているものを出力し、その後はレビューの送信、返信、チャットメッセージごとに 1 行出力（`--once`: 最初の報告で終了。エージェントはバックグラウンドで実行し、対応したら起動し直す） |
| `local-review prompt` | レビューの開始時にエージェントに渡す指示をプレーンテキストで出力 |
| `local-review list --all --json` | 未対応のコメントを Markdown か JSON（[schema](docs/schema/comments-v2.schema.json)）で出力。`--all` で返信済みも含める。`--archived`: アーカイブ済み |
| `local-review reply <id> --addressed -m "Fixed"` | コメントに返信。`--addressed`: コードを変更した。`-m` がなければ標準入力から読む |
| `local-review chat -m "..." --suggest "Add a test"` | チャットに回答（`-m -` で標準入力から）。`-m` がなければチャットを表示。`--working`: 作業中であることを示す |
| `local-review status --hook` | コメントの件数。`--hook` を付けると、待っているものがあるときだけリマインダーを出力 |
| `local-review worktrees` | サーバーが提供中のワークツリー。`local-review detach` でこのワークツリーの提供を停止 |
| `local-review clean --dry-run` | 解決済みスレッドと回答済みチャット（未回答のメッセージは残す）のアーカイブ、古いスナップショットの削除、提供の停止。`--all --force` ですべて破棄 |

## コードはローカルから出ません

サーバーは 127.0.0.1 だけで待ち受け、外部への通信は行いません。コミットも push もしません:

- `<git-dir>/local-review/state.json`: ワークツリーのコメント、レビュー、チャット（同じ場所に [`archive.json`](docs/schema/archive-v2.schema.json) と `trash/`）。
- `refs/local-review/<review-id>`: レビューを送信した時点の作業ツリーのスナップショット。「前回のレビュー以降」の表示に使います（index や stash には触れません）。
- `~/.local-review/worktrees.json`（または `$LOCAL_REVIEW_HOME`）: サーバーの再起動後に再び提供するワークツリーの一覧。

`.git` の中身と、秘密情報を含みそうなファイルは、切り替えに関係なく、パスを直接指定してもシンボリックリンク経由でも、一覧・表示・プレビュー・ダウンロード・書き込みのいずれもされません: `.env` と `.env.*`（`.example` `.sample` `.template` `.dist` を除く）、`*.key` `*.pem` `*.p12` `*.pfx` `*.ppk` `*.keystore` `*.jks`、`id_rsa*` `id_dsa*` `id_ecdsa*` `id_ed25519*`、`.netrc` `_netrc` `.pypirc` `.git-credentials` `.htpasswd` `credentials.json`。diff ではこうしたファイルを内容なしで一覧に出します。

## 開発

バックエンドは Go（`cmd/`、`internal/`）、UI は `web/` にある Svelte 5 + TypeScript で、`web/dist` にビルドして（コミット済み）バイナリに埋め込みます。

```sh
make build         # UI と ./local-review をビルド
make test          # go vet、Go のテスト、UI の型チェックとユニットテスト、リポジトリのチェック
make e2e           # Playwright の E2E テスト
make dev           # Go サーバー + Vite のホットリロード（http://127.0.0.1:5173/）
scripts/smoke.sh   # ビルドしたバイナリで、この README のコマンドをサンプルリポジトリ上で実行
```

開発の進め方（エージェントの役割分担、PR、レビュー）: [`docs/dev/workflow.md`](docs/dev/workflow.md)。`v*` タグを push すると、goreleaser が全プラットフォーム向けにリリースします。

## ライセンス

[MIT](LICENSE)
