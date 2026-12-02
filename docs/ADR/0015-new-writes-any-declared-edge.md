---
title: "docdag new は宣言済みの任意の辺・辺属性・retracts: を汎用フラグで書けるようにする"
status: accepted
date: 2026-12-02
depends-on: ["0001", "0003", "0007", "0009"]
---

# 0015: `docdag new` は宣言済みの任意の辺・辺属性・`retracts:` を汎用フラグで書けるようにする

## コンテキスト

`docdag new` は新規文書の frontmatter を設定から生成し、採番・テンプレート適用・前身文書の置換を 1 コマンドで行う入口である。しかし現行の実装は `adr` preset の 2 辺だけを前提にハードコードされており、[[0001]]・[[0003]] で導入した `spec` preset やカスタム辺・辺属性・`retracts:` を使うコーパスで破綻している。

コード監査により、次の 4 つの構造的欠陥を確認した。

1. **CLI フラグが 2 辺に固定されている**: `cmd/new.go#L46-L52` が受け付ける辺フラグは `--supersedes` と `--depends-on` のみであり、`internal/newdoc/newdoc.go#L71-L78` の `Request` 構造体と `internal/newdoc/newdoc.go#L297-L310` の `EdgeBlock` も `config.EdgeSupersedes` と `config.EdgeDependsOn` の 2 種を固定で参照している。`spec` preset の `about`・`enforces`・`deviates-from`・`measures`・`excepts`・`interop` や、ADR コーパスが部分置換用に独自宣言した `amends` のような辺は `new` から一切書けない。
2. **必須の辺属性を持つ辺で `docdag new` が常に失敗する**: `SpecPreset` は `supersedes` に `attrs.reason`（`required: true`、`one_of: [recurrence, premise-collapse, conflict, vocabulary]`）を宣言している（`config/preset.go#L457-L467`）。同様に `measures` は `agreement`・`model` を、`excepts` は `scope` を必須属性として持つ（`config/preset.go#L531-L571`）。ところが `internal/newdoc/newdoc.go#L335-L340` の `writeRefs` は必須属性が 1 つでもある辺を無条件に `model.ErrInvalidConfig` で拒否するため、`spec` コーパスでは `docdag new --supersedes` が成功する経路が存在しない。
3. **入力不備が設定エラー（exit 3）へ誤分類される**: `cmd/new.go#L155-L160` の `creationErr` は `model.ErrUnknownID` と `model.ErrIDConflict` だけを exit 1 に写像し、それ以外のエラー（`EdgeBlock` / `writeRefs` が返す `model.ErrInvalidConfig` を含む）をすべて `ioErr`（exit 3）に落としている。`docdag.yaml` 自体は妥当であるにもかかわらず、呼び出し側が属性を渡し忘れた、あるいは未宣言の辺種別を指定しただけで「設定または I/O エラー（exit 3）」と誤報される。
4. **`retracts:` を書く手段が無い**: 確定済み文書の誤った辺を append-only のまま訂正する組み込みキー `retracts:`（`config/config.go#L42`、`internal/graph/retract.go#L18-L121`）はすでにグラフ層に実装されているが、`docdag new` から訂正記録を生成するフラグが無い。

また `internal/newdoc/newdoc.go#L560-L589` の `NewPlan` は、新規文書の開始 status（`openingStatus`、単一 kind では `proposed`）を見ずに `req.Supersedes` の全前身へ `status: superseded` への書き換えを計画している。[[0009]] で「binding（`accepted`）な後継だけが前身に代わる」と定めた原則と食い違うため、汎用辺フラグ化とあわせて整合させる必要がある。

## 決定

`docdag new` に汎用的な辺・辺属性・訂正の 3 フラグ（`--edge` / `--edge-attr` / `--retract`）を導入し、設定に宣言された任意の辺と `retracts:` を決定的かつ入力検証付きで書き出せるようにする。

### D1. 汎用辺フラグ `--edge <type>=<ref>` と既存ショートハンド

- 反復可能な `--edge <type>=<ref>` を `docdag new` に追加し、有効な設定（`edges:`）に宣言された任意の辺種別を frontmatter に書けるようにする。
- 既存の `--supersedes <ref>` と `--depends-on <ref>` は、それぞれ `--edge supersedes=<ref>`、`--edge depends-on=<ref>` のショートハンド（糖衣）として維持し、後方互換性を保つ。
- `--edge supersedes=<ref>`（および `--supersedes <ref>`）が指定されたときの前身文書の書き換えは、[[0009]] の原則を維持し、**新規文書が binding（`accepted`）として開始する場合にのみ**実行する。`proposed` などの非 binding status で開始する場合は前身を書き換えず、`--dry-run` の `rewrites` も空とする。

### D2. 辺属性フラグ `--edge-attr`

- 反復可能な `--edge-attr` を 2 形式で受け付ける。
  - `--edge-attr <type>.<key>=<value>`: その `<type>` に指定されたすべての参照へ属性 `<key>` を付与する。
  - `--edge-attr <type>@<ref>.<key>=<value>`: 正規化後に `<ref>` と一致する 1 件の参照エントリだけに属性 `<key>` を付与する。全体指定と個別指定が同一キーに対して競合した場合は個別指定を優先する。
- 属性値は、書き出し前に `config.EdgeAttrSpec.Accepts`（`config/config.go#L420-L433`）で検証する（`one_of`、`number`、`date`（`YYYY-MM-DD`）、`string`）。
- 必須属性（`required: true`）が宣言された辺では、すべての参照エントリに対してその属性が揃っていることを作成前に検証する。属性を持つエントリは `{ref: "<id>", <key>: <value>, ...}` のマップ形、属性を持たないエントリは従来どおりスカラー形（`"<id>"`）で書き出す。

### D3. 訂正フラグ `--retract <from>,<edge>,<to>`

- 反復可能な `--retract <from>,<edge>,<to>` を `docdag new` に追加し、frontmatter の `retracts:` キーに `{from: "<from>", edge: <edge>, to: "<to>"}` を書き出す。
- `<edge>` は設定の `edges:` に宣言済みの辺種別でなければならない。`<from>` と `<to>` はどちらも ID 形式（`cfg.IDShaped` かつ正規化可能、`internal/graph/retract.go#L109-L116` と同基準）であることを作成前に検証する。

### D4. 入力エラーの終了コード（exit 2）と決定的出力

- 次の呼び出し側入力の不備は、設定自体は妥当であり引数の使い方が誤っているため、[[0007]] の終了コード契約に従い **exit 2**（usage error、`cmd/root.go#L32`）で失敗させる（`model.ErrInvalidConfig` による exit 3 にしない）。
  - 設定に未宣言の辺種別（`--edge` / `--edge-attr` / `--retract`）
  - 辺に未宣言の属性キー、または必須属性の欠落
  - 属性値の型・`one_of` 違反
  - `--edge` / `--edge-attr` / `--retract` の書式不正（区切り文字欠落、空キー、`<ref>` 不一致、非 ID 形式の端点など）
- エラーメッセージには、修正に使うべきフラグ（例: 必須属性欠落時に `--edge-attr <type>.<key>=<value>`）と許可された候補を明記する。
- 出力順は決定的とする。辺キーは設定の `edges:` 宣言順、各辺内の参照は指定順、マップエントリ内のキーは `ref` の後に属性名の辞書順、`retracts:` は辺キー群の後に指定順で書き出す。未指定だが当該 kind が宣言可能な辺のコメントスタブ出力は従来どおりその後ろに続ける。

## 根拠（調査結果・出典）

- **コード監査（本リポジトリ）**
  - `cmd/new.go#L46-L52` および `internal/newdoc/newdoc.go#L297-L310`: 辺入力が `supersedes` と `depends-on` の 2 種に固定されており、他辺種別と `retracts:` を書けない。
  - `config/preset.go#L464-L466`・`internal/newdoc/newdoc.go#L335-L340`・`cmd/new.go#L155-L160`: `SpecPreset` の `supersedes.attrs.reason`（`required: true`）に対して `writeRefs` が `model.ErrInvalidConfig` を返し、`creationErr` が exit 3 へ写像するため、`spec` コーパスで `docdag new --supersedes` が構造的に不可能になっている。
  - `config/config.go#L400-L448`: `EdgeAttrSpec` は `Accepts` と `Wants` をすでに備えており、`new` 側の入力検証に同じ述語をそのまま再利用できる。
  - `internal/graph/retract.go#L66-L121`: `retracts:` のスキーマ（`from` / `edge` / `to`、宣言済み辺、ID 形式の端点）はグラフ層で確定済みである。
- **Alt の ADR コーパスでの運用**: 確定済み文書の誤った辺を訂正する `retracts:` と、部分置換などコーパス固有の辺（`amends` 等）を実運用で扱う需要が確認されている。
- **終了コード契約（[[0007]]・`cmd/root.go#L23-L34`）**: exit 2 は「使い方の誤り（bad arguments or flags）」、exit 3 は「設定または I/O エラー」と定義されている。妥当な `docdag.yaml` に対して必須の `--edge-attr` を省略した失敗を exit 3 とするのはこの境界に反する。

## 検討した代替案

- **設定に宣言された辺ごとに 1 つずつ CLI フラグを動的生成する（例: `--enforces`, `--excepts`, `--amends`）** — 却下。`docdag new --help` の出力と受け付けるフラグ集合がコーパスごとに変化し、ドキュメント・シェル補完・汎用エージェント Skill の記述が安定しない。また `--id`・`--kind`・`--dir`・`--format` 等の組み込みフラグとカスタム辺名が衝突する危険がある。
- **標準入力から任意の YAML スニペットを受け取り frontmatter へ差し込む** — 却下。自由形式の YAML を検証せずに埋め込むと、未宣言の辺・属性欠落・型違反・不正な `retracts:` をそのまま書き出してしまい、`new` が「最初の `validate` を通る文書を作る」安全網として機能しなくなる。
- **`--supersedes` と `--depends-on` の 2 フラグのまま維持する（現状維持）** — 却下。`spec` コーパスでは `supersedes.attrs.reason` が必須のため `docdag new` で置換記録を作ること自体ができず、`about`・`excepts`・`measures`・`amends`・`retracts:` も手編集を強いられる。

## 影響とトレードオフ

- **得るもの**: `adr` / `spec` / カスタム設定のいずれのコーパスでも、宣言済みの任意の辺・辺属性・`retracts:` を `docdag new` だけで生成でき、作成時点で属性型・語彙・必須性・ID 形式が検証される。また入力不備が exit 2 として正しく分離され、スクリプトやエージェントが修正すべきフラグをエラー文面から直接読み取れる。
- **コマンド行の記述量**: 必須属性を持つ辺では `--edge supersedes=UZ-V-001 --edge-attr supersedes.reason=conflict` のようにフラグが長くなる。ただし既存の `--supersedes` / `--depends-on` はショートハンドとして残るため、属性を持たない ADR コーパスの使い勝手は変わらない。
- **`--edge-attr` の構文上の制約**: `<type>@<ref>.<key>=<value>` 構文は辺名に `@`・`.`・`=`、属性名に `.`・`=` を含まないことを前提とする。既存の `Config.Validate` 規則および実運用の YAML キー命名と整合するが、パーサ側では最初の `=` で値と左辺を分割し、左辺の最後の `.` で `<key>` を切り出すことで、`<ref>` に `.` や `/` を含む ID パターン（`conform/uz-v-001` 等）を壊さないようにする必要がある。
- **`proposed` 開始時の前身書き換え抑止**: 単一 kind の `adr` preset では既定の開始 status が `proposed` のため、`docdag new --supersedes` 実行直後に前身が自動書き換えされなくなる（[[0009]] との整合）。後継を採択（`accepted`）した時点で前身を `superseded` へ更新する運用となる。

## 関連ADR

- [[0001]] — `kinds:` と辺属性（`edges[].attrs`、`spec` preset の `supersedes.attrs.reason`・`measures.attrs`）を導入した。本決定はこれらを `docdag new` から記述可能にする。
- [[0003]] — `spec` preset に `about`・`excepts`（必須属性 `scope` 付き）・`interop` の各辺を追加した。汎用 `--edge` / `--edge-attr` によりこれらも `new` で作成できる。
- [[0007]] — fail-closed 原則と終了コード契約（exit 2 = 使い方エラー、exit 3 = 設定・I/O エラー）を明文化した。本決定の入力エラー分類はこれに従う。
- [[0009]] — binding（`accepted`）な後継だけが前身に代わる原則を定めた。`--edge supersedes=<ref>` による前身書き換えの発火条件は本原則に従う。
