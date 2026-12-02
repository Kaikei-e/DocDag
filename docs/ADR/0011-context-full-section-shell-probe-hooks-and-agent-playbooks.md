---
title: "context --section の全文抽出・shell 読み取り検知フック（strict 切替付き）・Playbook/Red Flags 構造でエージェント逸脱を防ぐ"
status: accepted
date: 2026-11-27
depends-on: ["0007", "0010"]
---

# 0011: `context --section` の全文抽出・shell 読み取り検知フック（strict 切替付き）・Playbook/Red Flags 構造でエージェント逸脱を防ぐ

## コンテキスト

[[0010]] で `docdag prime`、`context` 抜粋フォールバック、および Claude Code / Antigravity の両ネイティブプラグインを導入した。しかし、大規模 ADR コーパス（Alt 等）での実運用振り返りから、エージェントが依然として次の 4 パターンで `docdag` から逸脱し、実害（既存決定の設計意図の読み落としによる Context の記述漏れ）に至ることが判明した。

1. **着手時グラウンディングの欠落**: オーケストレータ自身が既存決定を読まず、ADR 執筆を後回しにする前提でワーカーブリーフへコマンドだけを書いて委任した。
2. **shell 経由の `grep` / `cat` への逆戻り（および `--section` の実装限界）**: 「読むファイルと探す語が分かっている」と判断して反射的に `grep` を選び、`context` は `Decision` の冒頭しか取れないと思い込んだ。さらにコード監査の結果、現行の `internal/brief/section.go`（`brief.Section`）は `--section` を明示指定しても見出し直下の第 1 段落（空行・コードフェンス前まで）しか返さず、空行を挟む Markdown 表（例外コード表など）や箇条書きを実際に切り落としていた。
3. **frontmatter 慣例確認のための `sed` / `head`**: `docdag query --fields` や `docdag stats --fields` で取れる情報を、Bash で 3 ファイルの先頭行を `sed` で読んで調べていた。
4. **題名のみによる `depends-on` 選定**: `query --binding` の題名一覧だけで 3 本の `depends-on` を選び、各 ID の `Decision` を `docdag context` で読まなかったため、既存決定（LLM critic の位置づけ）との関係を誤認した。

原因は 3 層に分解できる。

- **CLI 出力・案内の不足**: `docdag prime` と `--hint` に `--section` の例や shell コマンド回避・リンク前検証の案内が無く、かつ `--section` 自体が表・複数段落を返せなかった。
- **フックの盲点と減衰**: Claude Code の `PreToolUse` は `Read|Glob|Grep` のみで `Bash` が無監視であり、Antigravity の `PostToolUse` も `run_command` が無監視なうえ、会話全体で 1 回ヒントを出すと以降は完全沈黙（`$hinted_file` の単一マーカー）していた。冒頭 1 回の `SessionStart` 出力は数十ターン後に埋没する。
- **Skill / Rules が受動リファレンス型**: 既存の `skills/docdag/SKILL.md` の執筆手順は「変更・置換対象に `context` を実行」と書くのみで `depends-on` 等の辺ターゲット確認ゲートも着手前／委任前手順も無く、逸脱時の自己修正トリガー（Red Flags）も備えていなかった。

## 決定

CLI の抽出能力・設定駆動の shell 検知・両プラットフォームのフック・Playbook 型の Skill / Rules の 4 層を補強し、エージェントが `grep`/`sed`/`cat` や題名のみのリンクへ逸脱しにくい構造にする。

### D1. 明示的 `--section` 指定時に `<ref>` のセクション全文を返す（JSON スキーマ互換を維持）

- `internal/brief/section.go` に `FullSection(body, want)` を追加する。一致した H2/H3 見出しから次の同格以上の見出し（コードフェンス内を除く）までの全文——複数段落、Markdown 表、箇条書き、子見出し、コードブロック——をそのまま返し、前後空行のみ整える。
- `brief.Build` は `--section` が明示指定された場合のみ、クエリ対象の `b.Ref` に `FullSection` を適用する。隣接ノード（`ResolvesTo` / `Related` / `Ancestors` / `Descendants`）は従来どおり第 1 段落の `Section` を維持し、トークン予算（既定 2000、`--budget 0` で無制限）が隣接ノードで枯渇しないようにする。
- `docdag context` は単一 `<ref>` 契約および `Brief` の JSON スキーマ（`schema_version: 2`）を変更しない。`render.ContextText` のインデント関数はセクション内の空行へ末尾空白を付けないよう整える。

### D2. `docdag prime` に `--section` 案内と shell コマンド解析 `--hint-command` を追加する

- `docdag prime` の出力に、コーパス設定に適応した `docdag context <ref> --section <見出し>` 行（`sections.required` があれば非 Decision の必須見出し先頭候補、無ければ ADR では `Consequences`、多 kind では `<heading>`）、shell ツール（`grep`/`sed`/`cat`/`head`）回避の明記、および辺を張る前に各ターゲットへ `docdag context <id>` を実行する 1 行ルールを追加する。`--hint` のファイル案内にも `--section` を含める。
- 設定のみを参照し文書をパースしない `docdag prime --hint-command <shell-cmd>`（`--hint` とは排他、同時指定は exit 2）を Go 本体に実装する。[[0007]]・[[0010]] に従い、管理ディレクトリ判定と shell トークン解析を POSIX `sh` に分散させず Go に一元化する。
  - パイプ・`&&`・`;`・クォート・リダイレクト・`cd`・`for <var> in ...` ループを解釈し、`grep`/`rg`/`ag`/`ack`/`sed`/`head`/`awk`/`cat`/`tail`/`less`/`bat`/`ls`/`find`/`fd`/`tree`/`wc`/`stat` が管理文書または管理ディレクトリを対象にするときのみ、用途別ヒント（`sed`/`head`/`awk` には `query --fields` と `stats --fields`、`grep`/`cat` には `context <ref>` と `--section`、`ls`/`find` には `query --binding` と `stats`）を返す。
  - `docdag` 自身の実行、`git` コマンド、`sed -i` のインプレース編集、出力リダイレクト（`cat > ...`）、除外ファイル（`README.md` 等）、リポジトリルート `.` 単体は無音とする。設定不正時は [[0007]] に従い exit 3 で fail-closed とする。

### D3. Claude Code / Antigravity フックを `Bash` / `run_command` へ拡張し、opt-in strict モードを設ける

- **Claude Code（`hooks/hooks.json`・`scripts/docdag-pre-read.sh`）**: `PreToolUse` の matcher を `Read|Glob|Grep|Bash` へ広げる。`Bash` では `docdag prime --if-present --hint-command` を呼び、既定では `permissionDecision` を付けない非ブロック `additionalContext` を返す（[[0010]] の方針を維持）。環境変数 `DOCDAG_HOOK_STRICT=1` が設定された場合のみ、`Bash` の管理文書生読みに対して `permissionDecision: "deny"`（`permissionDecisionReason` に代替 `docdag` コマンドを明記）を返す。`Read`/`Glob`/`Grep` は strict 時も非ブロックを維持し、`context` 後の正当な全文 `Read` を妨げない。
- **Antigravity（ルート `hooks.json`・`scripts/agy-post-tool.sh`）**: `PostToolUse` の読み取り系 matcher に `run_command` を追加し、`docdag prime --if-present --hint-command ... --format json` でヒントをキューへ積む。重複抑止を会話全体 1 回限りから **ターゲット単位**（`read:<path>` / `cmd:<tool>:<path>`）に改め、同一ファイル連続読みのノイズを防ぎつつ、セッション後半で別 ADR を直接参照した際の再案内を維持する。Antigravity の `PreToolUse` は `decision`（`allow`/`deny`/`ask`/`force_ask`）が必須で権限中立なパススルー契約が無いため、既定プラグインに `PreToolUse` は追加しない（`allow` の返却は任意シェルコマンドの自動許可になり安全境界を破る）。

### D4. Skill と Rules を Playbook・ゲート・Red Flags 構造へ再構成する

- `skills/docdag/SKILL.md` に次の 3 要素を組み込む:
  1. **順序付き Playbook**: 「実装・ワーカー委任前のグラウンディング（オーケストレータ自身が先に `prime` / `query --binding` / `context` を読み、検証済み制約と前提 `docdag context <id>` をワーカーブリーフへ載せる）」および「記録の執筆・リンク・置換（`depends-on` / `supersedes` の全ターゲットを `docdag context <id>` で読んでから辺を張る必須ゲート、執筆後の `validate --touching` と `diff origin/main`）」。
  2. **Red Flags 表**: 実運用で観察された 4 つの言い訳（`grep`/`cat` の方が速い、`sed`/`head` で 3 本見れば足りる、題名だけで `depends-on` を選べる、ADR 確認は後回しでよい）それぞれについて何が壊れるかと代替コマンドを対比させる。
  3. **リポジトリ固有ライター Skill 向け指針**: `docs/agents.md` に、プロジェクト固有の ADR 執筆スキルへ「リンク前 `docdag context` ゲート」を組み込む手順を明記する。
- `rules/AGENTS.md`（Antigravity 常時ロード）にも、着手前グラウンディング・`--section`・リンク前 `context` 必須ゲート・ワーカーブリーフ規約を軽量に反映する。

## 根拠（調査結果・出典）

- **コード監査（本リポジトリ）** — `internal/brief/section.go` の `Section` → `directProse` は空行・コードフェンスで打ち切るため、複数段落や Markdown 表を含むセクションは `--section` を指定しても取得できなかった。また `hooks/hooks.json` は `Read|Glob|Grep` のみ、ルート `hooks.json` は `read_file|view_file|find_by_name|grep_search` のみで、`Bash` / `run_command` の `grep`/`sed`/`cat`/`head` を一切検知できなかった。`scripts/agy-post-tool.sh` は単一 `$hinted_file` の存在判定により会話 2 回目以降の別ファイル参照を無音にしていた。
- **Claude Code Hooks 仕様** — `PreToolUse` は `permissionDecision` を省略すれば既存権限を保持したまま `additionalContext` を注入でき、`permissionDecision: "deny"` と `permissionDecisionReason` でツール実行を拒否できる。<https://code.claude.com/docs/en/hooks>
- **Antigravity Hooks 仕様** — `PreToolUse` の `decision` は必須フィールド（`allow` / `deny` / `ask` / `force_ask`）であり未指定は fail-closed、`"allow"` は実行許可プロンプトをバイパスする。`PostToolUse` は `run_command` の `toolCall.args.CommandLine` を受け取り `{}` を返し、直後の `PostInvocation` で `injectSteps`（`systemMessage`）を注入できる。<https://antigravity.google/docs/hooks>
- **先行事例の参照（`pstack`、MIT ライセンス）** — Playbook の順序付きチェックリスト、プロキシではなく実物で検証するゲート規律（*Prove It Works*）、オーケストレータの事前調査とワーカーの前提指示フレーミング、およびアンチパターンの明示（Red Flags）という構成パターンを、クリーンルームで DocDag 固有の不変条件とコマンド体系へ適合させた。<https://github.com/cursor/plugins/tree/main/pstack>

## 検討した代替案

- **`Bash` の管理文書生読みを既定でブロック（`deny`）する** — ユーザー環境や既存ワークフローで正当なシェルスクリプト（監査スクリプト等）が予期せず止まるリスクがあり、[[0010]] の非ブロック既定方針と衝突する。既定は非ブロック案内とし、`DOCDAG_HOOK_STRICT=1` で厳格運用へ切り替えられる設計を採った。
- **`docdag context` を複数 `<ref>` 引数（`docdag context 0001 0002 0003`）へ拡張する** — `--format json` が引数 1 個のとき単一 `Brief` オブジェクト、複数のとき配列になると呼び出し側のパース契約が分岐する。単一 `<ref>` と `schema_version: 2` の契約を維持し、`--section` の全文抽出に絞った。
- **shell コマンドの検知を POSIX `sh` の正規表現で済ませる** — `docdag.yaml` のカスタム `dir:` や `preset: spec` の 8 ディレクトリ、`sed -i` / `git` / リダイレクト / クォートを `sh` で正確に判定すると、[[0007]]・[[0010]] で排除した「フックと本体ロジックの乖離」を再発させる。Go の `docdag prime --hint-command` に一元化した。
- **Antigravity でも `PreToolUse` で `DOCDAG_HOOK_STRICT=1` を強制する** — Antigravity の `PreToolUse` に権限中立なパススルー応答が無いため、非 strict 時に `"allow"` を返せば権限確認を回避してしまい、`"ask"` を返せばサンドボックス自動実行を阻害する。Antigravity では `PostToolUse` → `PostInvocation` のターゲット別案内に留めた。
- **`SKILL.md` を複数 Skill や `references/` に分割する** — オンデマンド段階開示の段数が増えるとエージェントが Playbook や Red Flags を読み落とす確率が上がる。単一 `SKILL.md` 内に簡潔な Playbook と Red Flags を収めつつ、`rules/AGENTS.md` にも常時ロード用の要点を持たせた。

## 影響とトレードオフ

- **得るもの** — `docdag context <ref> --section <見出し>` で例外コード表などの表・複数段落を含むセクション全文を直接取得でき、`Bash` / `run_command` での `grep`/`sed`/`cat`/`head`/`ls`/`find` に対してもその場で具体的な代替コマンドが出る。さらに Skill と常時 Rules に着手前グラウンディング・リンク前 `context` ゲート・Red Flags が組み込まれる。
- **`--section` 明示時のトークン消費増** — `<ref>` が長いセクション全体を持つ場合、既定 `--budget 2000` を超えると抜粋が省略されて `budget:` 行で通知される（`--budget 0` で無制限取得可能）。隣接ノードは第 1 段落のままなのでグラフ全体への影響は抑えられる。
- **Claude Code の `Bash` フック呼び出し回数** — コーパスが存在するリポジトリでは `Bash` 実行のたびに軽量な設定参照のみの `docdag prime --if-present --hint-command` が走る（文書パースを行わないため数ミリ秒で完了する）。旧バイナリで `--hint-command` が未実装の場合は無音 exit 0 で安全に縮退する。
- **Antigravity のターゲット別ヒント履歴** — `${PLUGIN_DATA}` の `<conv>.hinted` にターゲットキーを 1 行ずつ追記する。同一ファイルの反復読みは抑止されるが、別ファイルや別ツール種別（`read:` と `cmd:`）では再案内される。

## 関連ADR

- [[0007]] — fail-closed 原則。`docdag prime --hint-command` も不正設定で exit 3 を返し、管理パス判定をシェルスクリプトへ複製せず本体へ一元化した。
- [[0010]] — エージェント導線と両ネイティブプラグインの基盤。本決定は `prime`・`context`・両フック・Skill・Rules を実運用で判明した 4 種の逸脱に対して補強する。
