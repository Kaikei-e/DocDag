---
title: "単一 kind の設定でも id: で識別子の形を宣言できるようにする"
status: accepted
date: 2026-12-02
depends-on: ["0001", "0006"]
---

# 0014: 単一 kind の設定でも `id:` で識別子の形を宣言できるようにする

## コンテキスト

[[0001]] D1 は複数 kind の設定に対して `kinds.<k>.id` を導入し、両端アンカー付きの Go RE2 正規表現（`config.IDPattern` と `config.PatternNormalizer`、`config/normalize.go#L167-L198`・`#L260-L275`）で `UZ-V-001` のような非数値識別子を宣言できるようにした（`SpecPreset` の `config/preset.go#L160`・`#L358-L361`）。

一方、`kinds:` を宣言しない単一 kind 設定では、`Normalizer()`（`config/normalize.go#L298-L303`）・`EndpointNormalizer()`（`config/normalize.go#L313-L318`）・`IDShaped()`（`config/normalize.go#L354-L360`）がいずれも `if !c.Multikind()` で分岐し、`ADRNormalizer`（`config/normalize.go#L103-L140`、数字連なり `[0-9]+` とファイル名 `^[0-9]{3,6}(-[A-Za-z0-9-]+)?\.md$`）をハードコードしている。文書パースでも、単一 kind の `parse.File`（`internal/parse/parse.go#L329-L341`）はファイル名だけから識別子を読むのに対し、多 kind の `parse.KindFile`（`internal/parse/parse.go#L347-L367`）は frontmatter の `id:` を優先し無ければファイル名の stem を使う。

このため、`RFC-001` や `ADR-2025-01` のように数値連番以外の識別子体系を持つ単一種類の文書コーパスは、単一 kind のままでは DocDag を使えず、1 要素だけの `kinds:` 設定へ移行せざるを得なかった。`kinds:` へ移行すると、`docdag new` のたびに `--kind` と `--id` の両方が必須になり（`cmd/new.go#L61-L81`）、単一コーパスにとって不要な多 kind 構造を背負うことになる。

## 決定

**単一 kind 設定向けにトップレベル `id:` キーを追加し、`kinds.<k>.id` と同一のアンカー付き Go RE2 正規表現で識別子の形を宣言できるようにする。**

### D1. トップレベル `id:` の構文と排他制約（exit 3）

- `config.Config`（`config/config.go#L784-L829`）にトップレベル `ID string`（YAML タグ `id,omitempty`）を追加する。
- パターンの構文とコンパイル規則は `kinds.<k>.id` と完全に同一とする（`config.IDPattern` が両端を `^(?:<expr>)$` でアンカーした Go RE2 正規表現としてコンパイル・キャッシュする、`config/normalize.go#L260-L275`）。新たなパターン言語は導入せず、[[0001]] がすでに `kinds:` に認めた語彙をそのまま単一 kind へ開放する。
- 以下の設定は識別子モデルが矛盾するため、`model.ErrInvalidConfig`（exit 3）で拒否する。
  - `id:` と `kinds:` の併用（多 kind 設定では各 `kinds.<k>.id` が識別子の形を所有する）。
  - `id:` と `id_width:` の併用（宣言パターンはゼロ埋め幅を持たないため）。`validateWrittenKinds`（`config/load.go#L446-L457`）と同じくプリセット結合前の記述ファイルに対して検査し、利用者が `id_width:` を明示していない場合に `ADRPreset` 既定の `IDWidth: 4` と衝突しないようにする。
  - 正規表現としてコンパイルできない `id:` 値（`kinds.<k>.id` と同じく `Config.Validate` で exit 3）。

### D2. `id:` 指定時の識別子抽出・正規化・`docdag new` の振る舞い

- **識別子の抽出**: `id:` を宣言した単一 kind コーパスでは、文書の識別子は frontmatter に `id:` キーがあればその値、無ければファイル名から `.md` を除いた stem とする（`parse.KindFile`、`internal/parse/parse.go#L358-L365` と同じ規則）。
- **正規化と形状検査**: `Normalizer()`・`EndpointNormalizer()`・`IDShaped()`（`config/normalize.go#L298-L360`）は、単一 kind かつ `c.ID != ""` のとき `ADRNormalizer` ではなく `PatternNormalizer`（`IDPattern(c.ID)`）を使う。参照解決、`invalid_ref` / `dangling_ref` 判定、未管理ファイル判定もすべてそのパターンに従う。
- **`docdag new` の振る舞い**: 宣言パターンは連番を自動採番できないため、`id:` が設定された単一 kind コーパスでは `docdag new` に `--id` を必須とし（`--kind` は不要）、`<id>.md` を出力する（パターンが `/` を含む識別子であれば `internal/newdoc/newdoc.go#L170-L176`・`#L209-L210` と同じく `path.Base(id) + ".md"` と frontmatter `id:` 出力を行う）。
- **`id:` 未指定時の完全互換**: `id:` を書かない単一 kind 設定では、数値連番の正規化・`id_width:`・ファイル名規則・`docdag new` の自動採番のいずれも一切変えない。

## 根拠（調査結果・出典）

- **コード監査（本リポジトリ）**
  - `config/normalize.go#L108-L137` の `ADRNormalizer` は数字連なり `[0-9]+` と `^[0-9]{3,6}(-[A-Za-z0-9-]+)?\.md$` に固定されており、`Normalizer()`（`#L298-L303`）・`EndpointNormalizer()`（`#L313-L318`）・`IDShaped()`（`#L354-L360`）は `!c.Multikind()` のとき無条件でこれへフォールバックしていた。
  - `config/normalize.go#L167-L198` の `PatternNormalizer` と `#L260-L293` の `IDPattern` / `KindNormalizer` は、`SpecPreset` の `UZ-V-001` 等（`config/preset.go#L160`）向けにすでに本番稼働している。Go 標準ライブラリ `regexp`（RE2）はバックトラックしない線形時間照合を保証し、任意パターンによる ReDoS を起こさない。
  - `internal/parse/parse.go#L329-L367` は単一 kind（`File`）と多 kind（`KindFile`）で識別子取得経路が分かれており、`KindFile` 側にはすでに「frontmatter `id:` 優先、無ければファイル名 stem」の規則が実装されている。
  - `config/load.go#L446-L457` の `validateWrittenKinds` は、`ADRPreset` が補う既定 `id_width: 4` と利用者が明示した `id_width:` を区別するため、プリセット結合前のファイルに対して `kinds:` との排他を検査している。トップレベル `id:` と `id_width:` の排他も同じ境界で整合的に検査できる。
  - `cmd/new.go#L61-L81` の `checkKind` と `internal/newdoc/newdoc.go#L170-L176` の `KindFilename` は、`spec.ID != ""` のときに `--id` を必須とし `<id>.md` を生成する規則をすでに確立している。
- **既存決定との整合** — [[0001]] の「単一 kind は多 kind の特殊形であり、新しい式・パターン言語を足さない」という方針と、[[0006]] の公開 `Config` 安定 API・YAML 往復契約にそのまま沿う。

## 検討した代替案

- **非数値 ID が必要なら `kinds:` へ移行させる（現状維持）** — 不採用。1 種類の文書（RFC や年次付き ADR）を管理したいだけなのに 1 要素の `kinds:` を宣言させ、毎回の `docdag new` で `--kind` 指定を強いるのは利用者に不要な負担をかける。
- **`id_prefix:` と `id_width:` の組み合わせを導入する** — 不採用。`RFC-001` のような固定接頭辞＋連番は表せても、`ADR-2025-01`（年次＋連番）やカテゴリ記号付き ID を表現できない。また `kinds.<k>.id` とは別系統の識別子宣言を増やすことになり、設定語彙が分裂する。
- **glob パターン（`RFC-*` 等）を導入する** — 不採用。`kinds.<k>.id` がすでに Go RE2 正規表現を使っているところに第 2 のパターン言語を持ち込むことになり、桁数や文字種の厳密な制約も書けない。[[0001]] の語彙最小化に反する。

## 影響とトレードオフ

- **得るもの** — `RFC-001` や `ADR-2025-01` のような非数値識別子を使う単一 kind コーパスが、`kinds:` へ移行せず `docdag.yaml` へ `id:` を 1 行足すだけで運用できる。`docdag new` も `--kind` 不要で `--id` だけ指定すればよい。
- **自動採番とスラッグ付きファイル名の制約** — `id:` を宣言した場合、パターンから「次の ID」を一意に算出できないため `docdag new` では `--id` が必須になる。既定ファイル名も `{id}-{slug}.md` ではなく `<id>.md` となる（スラッグ付きファイル名を使いたい場合は frontmatter に `id:` を明記する）。これは `kinds.<k>.id` と同じトレードオフである。
- **移行時の設定調整** — 既存の `adr` preset 設定へ `id:` を足す際、明示していた `id_width:` が残っていると exit 3 になるため削除が必要になる。
- **後方互換性と公開 API（[[0006]]）** — `config.Config` への `ID`（`yaml:"id,omitempty"`）追加は後方互換であり、`id:` を宣言しない既存設定の動作および YAML 往復出力は一切変化しない。

## 関連ADR

- [[0001]] — `kinds.<k>.id` のアンカー付き Go RE2 パターンと `PatternNormalizer` を導入し、語彙を最小限に保つ方針を定めた。本 ADR はその同一語彙を単一 kind のトップレベル `id:` へ開放する。
- [[0006]] — 公開 `config.Config` の安定フィールド・YAML タグおよび YAML 往復契約を定めた。本 ADR の `id:` 追加はこの安定契約に対する後方互換な拡張である。
