---
title: "ステータスの正は frontmatter とし、DocDag が前身を書き換えるときは本文末尾に置換注記を追記できるようにする"
status: accepted
date: 2026-12-02
depends-on: ["0006", "0008", "0009"]
---

# 0016: ステータスの正は frontmatter とし、DocDag が前身を書き換えるときは本文末尾に置換注記を追記できるようにする

## コンテキスト

append-only ゲート（`docdag validate --immutable-since <rev>`）を有効にしたコーパスでは、一度確定した記録（`accepted` / `superseded` / `withdrawn`）の既存行の改変が禁じられ、frontmatter の `status` 変更と本文末尾への追記だけが許されている（`internal/graph/immutable.go#L170-L188`・`internal/graph/immutable.go#L267-L285`）。

一方、MADR や Nygard 形式を採用する多くの ADR コーパスでは、本文にも `## Status` 節（例: `Accepted`）が書かれている。ゲートの下で文書が置換されると、frontmatter の `status:` は `superseded` に更新されるが、本文の `## Status` 節は既存行であるため編集できず `Accepted` のまま凍結される。

Alt の ADR コーパスを点検したところ、この乖離が実害として確認された。

- Alt の `superseded` 107 件のうち 6 件で、frontmatter は `superseded` なのに本文の `## Status` が `Accepted` のまま残っていた。
- append-only ゲートを運用し続ける限り、今後は置換のたびに同じドリフトが 1 件ずつ確実に増える。
- Alt は対処として、該当文書の末尾に「frontmatter が正であり、上の Status 節は執筆時点の記録である」旨の注記を 1 行手動で追記した。

DocDag 本体の実装を確認すると、`internal/newdoc/newdoc.go#L412-L443` の `RewriteStatus` は frontmatter 内の `status:` 行のみを書き換えて本文 `src[end:]` を一切触らず、`internal/graph/fix.go#L50-L51` の `status_drift` 修正提案も `set status: superseded in <path>` のみを返す。また、frontmatter と本文のどちらがステータスの正であるかがドキュメント上に明記されていない。

## 決定

文書のライフサイクル状態の権威を frontmatter の `status:` に一本化し、DocDag は本文の散文を書き換えない。そのうえで、前身の status を書き換える際に本文末尾へ定型の置換注記を追記できる opt-in 設定 `supersede_note:` を導入する。

### D1. frontmatter の `status:` を唯一の正とし、本文は編集しない

- ライフサイクル状態（`accepted` / `superseded` 等）の権威は frontmatter の `status:`（設定された `status_field:`）のみとする。
- DocDag は本文中の `## Status` 節などの散文を解釈・改変しない。
- 設定ドキュメントにおいて、frontmatter が唯一の正であること、および [[0008]] の `sections:` で `Status` 節を必須にした場合は append-only ゲートの下で本文側の節が執筆時点の記録として古くなり得ることを明記する。

### D2. オプション設定キー `supersede_note:` による末尾追記

- `config.Config`（`config/config.go#L784-L829`）にトップレベルの任意文字列キー `supersede_note:`（YAML タグ `yaml:"supersede_note,omitempty"`）を追加する。空文字列または未指定のときは無効（既定 OFF）とし、[[0006]] の YAML 往復契約を維持する。
- 文字列内で展開するプレースホルダは次の 2 つのみとする。
  - `{id}`: 置換した側（後継文書）の正規化済み ID
  - `{date}`: 書き換え日（`YYYY-MM-DD`）
- **DocDag 自身が前身の status を書き換えるとき**（すなわち `docdag new` が [[0009]] の条件を満たして `accepted` として開始する後継を作成し、前身を `superseded` へ書き換えるとき）、`supersede_note:` が非空であれば、展開した注記文字列を空行 1 行を挟んで本文末尾の最終行として追記する。
- 追記時は既存ファイルの改行コード（LF / CRLF）を `RewriteStatus`（`internal/newdoc/newdoc.go#L447-L468`）と同様に保持する。
- 追記される注記は ATX 見出しを追加しない通常の 1 行であるため、[[0008]] の `sections:`（`missing_section` / `section_order`）に抵触せず、本文末尾への純粋な追記であるため `internal/graph/immutable.go#L267-L285` の `bodyDivergence` を通過し `--immutable-since` にも違反しない。

### D3. 手動書き換え時の `status_drift` の `fix:` 案内

- 後継が `proposed` として作成されたのちに採択（`accepted`）され、書き手が前身の status を手で書き換える経路でも注記の付け忘れを防ぐため、`supersede_note:` が設定されているときは `status_drift`（`internal/graph/fix.go#L50-L51`）の `fix:` 文面に、同じ置換注記を本文末尾へ追記する案内を含める。
- `supersede_note:` が空・未指定のときは、`status_drift` の `fix:` 文面は従来どおり変更しない。

## 根拠（調査結果・出典）

- **Alt の ADR コーパスの点検**: Alt の `superseded` 107 件中 6 件で、append-only ゲート下で frontmatter だけが更新され本文 `## Status` が `Accepted` のまま取り残された。Alt は末尾 1 行の手動追記で対処しており、これを DocDag の opt-in 機能として自動化しつつ、どちらが正かを文書化することが提案された。
- **コード監査（本リポジトリ）**
  - `internal/newdoc/newdoc.go#L412-L443`: `RewriteStatus` は frontmatter 領域のみを書き換えて本文 `src[end:]` を無変更で連結する。
  - `internal/graph/immutable.go#L150-L153`・`internal/graph/immutable.go#L267-L285`: `bodyDivergence` はコミット済み本文の末尾空白を除いた行頭一致のみを検査するため、空行を挟んだ末尾追記はそのまま許可される。
  - `internal/graph/fix.go#L50-L51`: `status_drift` の `fix:` は `set <field>: <value> in <path>` のみであり、末尾注記の案内を持たない。
  - `config/config.go#L784-L829`: `Config` の公開フィールドと YAML タグは [[0006]] の往復契約の対象であり、任意の文字列キー（`omitempty`）の追加は既存設定と後方互換である。

## 検討した代替案

- **本文の `## Status` 節を DocDag が直接書き換える** — 却下。既存行の変更になるため `--immutable-since` の append-only 不変条件を破る。さらに見出し表記（`## Status` / `## ステータス` / インライン記述）や文体がコーパスごとに異なり、DocDag が散文を推定して書き換えると誤改変の原因になる。
- **`supersede_note:` に既定文言を入れてデフォルト ON にする** — 却下。既存のすべてのコーパスで `docdag new` が書き換える前身ファイルのバイト列が変わり、特定の言語（英語・日本語）や書式を押し付けることになる。opt-in にして各コーパスが自身の言語・書式で宣言できるようにした。
- **本文に新しい必須セクション（例: `## Supersession History`）を要求する** — 却下。すべてのコーパスに特定の見出し構造を強いることになり、[[0008]] の「テンプレートの見出し構造を押し付けない」原則に反する。

## 影響とトレードオフ

- **得るもの**: 「frontmatter が正、本文は執筆時点の記録」という境界が仕様として明確になる。`supersede_note:` を設定したコーパスでは、append-only ゲートや `sections:` 検査を一切緩めることなく、置換済み文書を読む人間・エージェントへ本文末尾で最新状態を伝えられる。
- **本文に注記が無い状態の許容**: `supersede_note:` は書き換え時の補助機能であり、注記の有無を検証する構造チェック（エラー／警告）は新設しない。既存の置換済み文書へ遡って注記を強制せず、過去の記録を書き換える必要も生じない。
- **プレースホルダの制限**: `{id}` と `{date}` に限定しているため、後継のタイトルや置換理由（`reason`）を注記へ差し込むことはできない。複雑なテンプレート記法や式展開を入れないことで設定の単純さと予測可能性を優先した。
- **`proposed` 後継における手動追記**: [[0009]] により `proposed` 作成時点では前身を書き換えないため、採択時に書き手が前身の status を更新する場面では `status_drift` の `fix:` 案内を頼りに末尾追記を行う必要がある。

## 関連ADR

- [[0006]] — 公開 `Config` の YAML 往復契約と multi-kind の `append_only`（`--immutable-since`）を定めた。`supersede_note:` はこの契約の下で追加される。
- [[0008]] — opt-in の `sections:` 見出し検査を定めた。本決定の追記注記は見出しを増やさないため `section_order` / `missing_section` と衝突しない。
- [[0009]] — binding（`accepted`）な後継だけが前身を置き換える原則を定めた。DocDag が前身の status 書き換えと同時に注記を追記する発火条件はこれに一致する。
