---
title: "フック処理を Go の docdag hook サブコマンドへ移し、scripts/ は薄いシムにする"
status: accepted
date: 2026-12-02
depends-on: ["0007", "0010", "0011"]
---

# 0018: フック処理を Go の `docdag hook` サブコマンドへ移し、`scripts/` は薄いシムにする

## コンテキスト

[[0010]] と [[0011]] により、Claude Code 用 3 本（`scripts/docdag-session-start.sh` / `scripts/docdag-pre-read.sh` / `scripts/docdag-validate.sh`）と Antigravity 用 3 本（`scripts/agy-session-start.sh` / `scripts/agy-post-tool.sh` / `scripts/agy-post-invocation.sh`）の計 6 本の POSIX シェルスクリプトで両プラットフォームのフックを運用している。しかし現行のシェルスクリプト実装を監査したところ、次の構造的な欠陥と乖離が明らかになった。

1. **プラットフォーム間のバグ非対称**: `scripts/docdag-validate.sh#L22-L25` の `case "$file_path"` は `*/docdag.yaml)` のみに一致し、相対パス `"docdag.yaml"` の編集が `*) exit 0 ;;` へ落ちて `docdag lint` をスキップする。Antigravity 側の `scripts/agy-post-tool.sh#L68` には `*/docdag.yaml|docdag.yaml)` の修正が入っているが、Claude Code 側へ反映されていない。
2. **コーパス検出とフォールバックの重複・本体との乖離**: `has_corpus` の判定が 4 本のスクリプト（`scripts/docdag-session-start.sh#L10-L21`、`scripts/docdag-pre-read.sh#L17-L28`、`scripts/agy-session-start.sh#L20-L31`、`scripts/agy-post-tool.sh#L35-L45`）に複製されており、`config/load.go#L39-L73`（`Discover`）が実施するディスク上の大文字小文字照合（`matchesOnDiskCase`）や文書ファイル名パターン照合と乖離している。さらに旧バイナリ向けの `unknown command "prime"` AWK フォールバックも `scripts/docdag-session-start.sh#L53-L107` と `scripts/agy-session-start.sh#L73-L120` に二重実装されている。
3. **`jq` 強依存と過剰なプロセス起動**: 6 本中 4 本（`scripts/docdag-validate.sh#L13-L16`、`scripts/docdag-pre-read.sh#L13-L15`、`scripts/agy-post-tool.sh#L10-L13`、`scripts/agy-post-invocation.sh#L9-L12`）が `jq` を必須としており、Windows や `jq` 未導入環境でフックが動作しない。加えて `scripts/agy-post-tool.sh#L15-L166` は 1 回の読み取り／コマンド実行あたり最大 6 回の `jq` 呼び出しに `tr`・`grep`・`docdag` の起動が重なり、`scripts/agy-post-invocation.sh#L14-L37` もターンごとに `jq` を 2 回起動する。
4. **ネストしたコーパスの見落とし**: モノレポ内の `services/x/docdag.yaml` のようなネスト構成では、リポジトリルート直下に `docdag.yaml` や既知ディレクトリが無いため `SessionStart` と読み取りヒントが一切発火しない。Markdown 編集時も `scripts/docdag-validate.sh#L65`・`scripts/agy-post-tool.sh#L100` がリポジトリルートから `docdag validate --touching "$file_path" --if-managed` を実行するため、管理外と判定されて無音 exit 0 で抜けてしまう。
5. **Claude Code 側のヒント重複抑止欠如**: `scripts/agy-post-tool.sh#L27`・`#L142-L144`・`#L162-L164` は `${conv_id}.hinted` でターゲット単位の重複抑止を行うが、`scripts/docdag-pre-read.sh#L30-L82` には重複抑止が無く、同一ファイルへの反復 `Read` / `Bash` のたびに同一ヒントを毎回注入する。
6. **テストカバレッジと OS 制約**: `cmd/plugin_test.go#L1003-L1116`（`TestAntigravityHooksRoundTrip`）は Windows および `jq` 不在時にスキップされ、`agy` スクリプトの正常系の一部しか検証できていない。

[[0011]] で shell コマンド解析を `docdag prime --hint-command` として Go へ寄せた延長線上で、残るフック処理本体も Go バイナリへ集約する必要がある。

## 決定

**全フックのペイロード解析・判定・状態管理を Go の `docdag hook` サブコマンドへ移し、`scripts/` 配下の 6 本は `docdag` の有無と互換性だけを扱う薄い POSIX シムにする。**

1. **サブコマンド体系**:
   - Claude Code 用: `docdag hook claude <session-start|pre-tool-use|post-tool-use>`
   - Antigravity 用: `docdag hook agy <session-start|post-tool-use|post-invocation>`
   - 各サブコマンドはフックペイロード JSON を標準入力から読み、現行 6 スクリプトの stdout・stderr・終了コード契約（[[0007]] の予期せぬ失敗時 exit 2、[[0010]] の Antigravity `{}` / `injectSteps` キュー連携、[[0011]] の `DOCDAG_HOOK_STRICT=1` による Claude `Bash` 拒否）をそのまま再現する。
2. **設定解決と管理パス判定の共有**:
   - コーパス発見・管理パス判定は `config/load.go#L39-L73`（`Discover` / `Resolve`）、`cmd/validate.go#L62-L77`・`#L219`（`touchesManagedDir`）、および `prime --hint` / `--hint-command` と同一の Go 実装を共有する。シェルスクリプト側の `has_corpus` 複製を廃止する。
3. **ネストしたコーパスの探索と `docdag.yaml` 判定**:
   - 対象ファイルパスから親ディレクトリ方向へ最も近い `docdag.yaml` を探索し、リポジトリルートで探索を打ち切る。これにより `services/x/docdag.yaml` 配下の編集・読み取りでも正しいコーパス設定で `validate` / `lint` / ヒント生成を行う。
   - 設定ファイル編集の判定はパス末尾パターンの文字列照合ではなくベース名（`filepath.Base(path) == "docdag.yaml"`）で行い、相対パス `"docdag.yaml"` の編集漏れを解消する。
4. **Claude Code 側のセッション単位・ターゲット単位の重複抑止**:
   - `docdag hook claude pre-tool-use` はペイロードの `session_id` をキーとして一時ディレクトリ配下に状態を持ち、Antigravity（`${conv_id}.hinted`）と同様にターゲット単位でヒントを重複抑止する。
5. **`scripts/` の薄い POSIX シム化と `hooks.json` の維持**:
   - 6 本の `scripts/*.sh` は次の 3 分岐のみを担う薄い POSIX シムへ縮小する:
     - `docdag` が `PATH` に無い場合: 現行どおり `"enforcement is OFF"` 通知（または読み取り系／`PostInvocation` では無音／`{}`）を返して exit 0。
     - `docdag` は存在するが `hook` サブコマンドを持たない旧バイナリの場合: アップグレード案内を添えて非ブロッキングの exit 0 で終了する。
     - それ以外: `exec docdag hook <platform> <event>` で Go 本体へ引き渡す。
   - `hooks/hooks.json#L1-L42` とルート `hooks.json#L1-L40` の参照先は引き続き `scripts/*.sh` を指す。
6. **振る舞いテストの Go 移行**:
   - フックの振る舞いテスト（両プラットフォームの全イベント、ネストコーパス、相対 `docdag.yaml`、重複抑止、strict モード、異常系）を `cmd/hook_test.go` へ移し、Windows を含む全 OS で `sh` や `jq` に依存せず実行する。

## 根拠（調査結果・出典）

- **コード監査（本リポジトリ）**:
  - `scripts/docdag-validate.sh#L22-L25` は `*/docdag.yaml)` のみを受け付け、`scripts/agy-post-tool.sh#L68` の `*/docdag.yaml|docdag.yaml)` と不整合である。
  - `has_corpus` が `scripts/docdag-session-start.sh#L10-L21`、`scripts/docdag-pre-read.sh#L17-L28`、`scripts/agy-session-start.sh#L20-L31`、`scripts/agy-post-tool.sh#L35-L45` の 4 箇所に重複し、`config/load.go#L39-L73` の `Discover` と挙動が一致していない。
  - `unknown command "prime"` の AWK フォールバックが `scripts/docdag-session-start.sh#L53-L107` と `scripts/agy-session-start.sh#L73-L120` に重複している。
  - 6 本中 4 本（`scripts/docdag-validate.sh#L13-L16`、`scripts/docdag-pre-read.sh#L13-L15`、`scripts/agy-post-tool.sh#L10-L13`、`scripts/agy-post-invocation.sh#L9-L12`）が `jq` を必須とし、`scripts/agy-post-tool.sh#L15-L166` は 1 回の呼び出しで `jq` を最大 6 回（加えて `tr`・`grep`・`docdag`）起動する。
  - `scripts/docdag-pre-read.sh#L30-L82` には重複抑止が無く、`cmd/plugin_test.go#L1003-L1116`（`TestAntigravityHooksRoundTrip`）は Windows・`jq` 不在環境でスキップされる。
- **既存決定との整合**: [[0011]] D2 で管理パス判定と shell コマンド解析を Go 本体へ一元化した原則を、JSON パース・設定探索・状態管理を含むフック層全体へ適用するものである。

## 検討した代替案

- **共有ライブラリ `scripts/lib.sh` を作ってシェルスクリプトのまま修正する** — `docdag.yaml` マッチングや `has_corpus` の重複は減らせるが、`jq` への強依存、ツール呼び出しごとの多重プロセス起動、Windows 非対応、および `config/load.go` の設定発見ロジックとシェル側の乖離という根本問題が残る。[[0011]] で Go へ寄せ始めた設計方針に逆行するため不採用とした。
- **`hooks/hooks.json` とルート `hooks.json` から `docdag hook ...` を直接呼ぶ** — シムを無くせるが、`docdag` が `PATH` に無い環境でホスト側がコマンド起動失敗（フックエラー）として扱い、[[0007]] が定める非ブロッキングの `"enforcement is OFF"` 通知を出せない。また旧バイナリ環境でも `unknown command "hook"` がそのまま失敗になるため、シムを残す方式を採った。

## 影響とトレードオフ

- **得るもの** — フック 1 回の実行が単一 Go プロセスで完結し、`jq` 依存と多重フォークが消える。ネストしたモノレポ構成・相対 `docdag.yaml`・Claude 側の重複抑止が両プラットフォームで揃い、振る舞いテストが Windows を含む全 OS の CI で常時実行される。
- **失うもの・残る制約** — シム自体は POSIX `sh` のまま残るため、`hooks.json` 経由の自動起動は引き続き POSIX シェル環境を前提とする（ただし `docdag hook` サブコマンド自体は Windows ネイティブでも直接実行・テスト可能になる）。また、旧バイナリ環境で `hook` 未実装の場合は `prime` / `validate` への旧フォールバックを行わず、アップグレード案内を出して非ブロッキング終了する挙動へ簡素化される。
- **引き受けるリスク** — シムが旧バイナリを判定する際に 1 回だけ `docdag hook` の終了状態を確認する経路、または `docdag` が正常な現行バイナリなら `exec` 1 回で済む経路の設計で、起動オーバーヘッドやエラー出力がホスト側の JSON パース契約（Antigravity は stdout に常に有効な JSON を要求）を壊さないよう、シム側でも契約テストを維持する必要がある。

## 関連ADR

- [[0007]] — fail-closed 原則。`docdag` の予期しない失敗を exit 2 でブロックしつつ、バイナリ不在時は `"enforcement is OFF"` 通知で非ブロッキングとする契約を本 ADR でも維持する。
- [[0010]] — Claude Code / Antigravity 両ネイティブプラグインと 6 本のフックスクリプト基盤。本 ADR はその実装本体を Go の `docdag hook` へ移す。
- [[0011]] — `prime --hint-command` による Go 一元化・`DOCDAG_HOOK_STRICT=1`・Antigravity ターゲット別重複抑止。本 ADR は Go 一元化をフック全体へ完了させ、ターゲット別重複抑止を Claude Code 側にも揃える。
