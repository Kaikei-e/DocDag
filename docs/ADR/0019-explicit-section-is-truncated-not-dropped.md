---
title: "明示した --section は予算超過でも落とさず切り詰め、トークン見積もりを文字幅で数える"
status: accepted
date: 2026-12-02
depends-on: ["0010", "0011"]
---

# 0019: 明示した `--section` は予算超過でも落とさず切り詰め、トークン見積もりを文字幅で数える

## コンテキスト

[[0011]] D1 で、`docdag context <ref> --section <見出し>` を明示指定した際に `<ref>` へセクション全文（`FullSection`）を返すよう拡張し、同時に「既定 `--budget 2000` を超えると抜粋が省略されて `budget:` 行で通知される」というトレードオフを受け入れた（`docs/ADR/0011-context-full-section-shell-probe-hooks-and-agent-playbooks.md#L29-L33`・`#L73`）。

しかし実コーパス（本リポジトリ自身の日本語 ADR 群を含む）で運用したところ、この「超過したら丸ごと空にする」挙動とバイト長ベースのトークン見積もりが組み合わさり、明示的に要求したセクションすら空で返る問題が頻発した。コード監査で確認された原因は次の 3 点である。

1. **`applyBudget` が `<ref>` を隣接ノードと同一視して丸ごと落とす**: `internal/brief/brief.go#L129-L144`（`entries()`）は `&b.Ref` と隣接ノードを 1 列に並べ、`internal/brief/brief.go#L286-L308`（`applyBudget`）は各エントリの 1 行ヘッダ分を先払いしたうえで、抜粋が `used + cost > limit` を超えた瞬間に `e.Excerpt = ""` として丸ごと破棄する。`applyBudget` は `--section` が明示指定されたかどうかを受け取っていない（`internal/brief/brief.go#L196`）ため、利用者が名指しで要求した `<ref>` のセクションであっても、既定予算 2000 トークン（`DefaultBudget`、`#L25`）を 1 トークンでも超えると本文が完全に空になる。
2. **フッターに `--budget 0` の案内が無い**: テキスト出力（`internal/render/context.go#L34-L37`）の `budget: %d tokens, %d used, %s without an excerpt` と Markdown 出力（`internal/render/context.go#L124-L127`）のいずれにも `--budget 0` で無制限取得できる旨が書かれておらず、呼び出し元エージェントが `--budget 0` で再実行せず生の `Read` / `grep` へ逆戻りする原因になっている。
3. **UTF-8 バイト長による日本語の約 3 倍過大見積もり**: `internal/brief/brief.go#L310-L312` の `tokens(s)` は `(len(s) + charsPerToken - 1) / charsPerToken`（`charsPerToken = 4`、`#L32`）と UTF-8 のバイト数を 4 で割っている。ASCII は 1 文字 1 バイト（0.25 トークン/文字）だが、日本語・CJK 文字は UTF-8 で 3 バイト（0.75 トークン/文字）を占めるため、同じ情報量の英文に比べて約 3 倍の予算を消費する。実際、本リポジトリで `go run ./cmd/docdag context 0001 --section 決定` や `0004 --section 決定` を実行すると、`ref` の抜粋が丸ごと空になり `budget: 2000 tokens, ... without an excerpt` だけが残る。

本 ADR は [[0011]] が引き受けたこのトレードオフを改訂し、明示的 `--section` の実用性と多言語コーパスでの予算見積もり精度を回復する。

## 決定

**明示的に `--section` を指定したときの `<ref>` 抜粋は予算超過でも破棄せず境界で切り詰めて返し、トークン見積もりを UTF-8 バイト数から文字幅単位のルーン計測へ改める。**

1. **明示的 `--section` 指定時の `<ref>` 切り詰めと劣化順序**:
   - `--section` が明示指定された場合、`applyBudget` は隣接ノード（`ResolvesTo` / `Related` / `Ancestors` / `Descendants`）の抜粋を先に落として `<ref>` 用の残予算を確保し、`<ref>` の抜粋は決して空にしない。
   - 隣接ノードをすべて落としても `<ref>` の抜粋が残予算を超える場合は、行境界で切り詰める（単一行が残予算を超える場合は UTF-8 文字境界＝ルーン境界で切り詰め、マルチバイト文字を途中で分断しない）。
   - 切り詰めた抜粋の末尾には `--budget 0` を明記した切り詰めマーカー（例: `... [truncated; pass --budget 0 for full section]`）を付与する。
2. **JSON スキーマ互換の維持**:
   - `brief.Entry`（`internal/brief/brief.go#L62-L69`）に `truncated` ブールフィールド（`json:"truncated,omitempty"`）を追加し、`<ref>` の抜粋が切り詰められたときのみ `true` を出力する。
   - 追加フィールドのみの互換拡張であり、`Brief` の `schema_version: 2`（`internal/brief/brief.go#L20`）は変更しない。
3. **テキスト／Markdown フッターへの `--budget 0` 案内追加**:
   - `internal/render/context.go#L34-L37`（テキスト）および `internal/render/context.go#L124-L127`（Markdown）の `budget:` / `Budget:` フッターを、抜粋の省略または切り詰めが発生したときに `--budget 0` での全量取得を案内する文面へ更新する。
4. **文字幅ベースのトークン見積もり**:
   - `tokens(s)`（`internal/brief/brief.go#L310-L312`）を UTF-8 バイト長からルーン走査へ置き換える。
   - 各ルーンを幅単位で数え、通常の狭い文字（ASCII 等）を `1` 単位、広い文字（漢字・ひらがな・カタカナ・ハングル・全角記号等の East Asian Wide / Fullwidth 相当）を `2` 単位とし、`tokens = ceil(units / 4)`（`(units + 3) / 4`）で算出する。
5. **非明示時の挙動不変**:
   - `--section` を指定しない通常の `docdag context <ref>` では、[[0010]] D2 の既定抜粋フォールバックおよび従来の丸ごと省略（`applyBudget` の既存動作）を変更しない。

## 根拠（調査結果・出典）

- **本リポジトリでの実測**:
  - `go run ./cmd/docdag context 0001 --section 決定` を既定予算で実行すると `budget: 2000 tokens, 276 used, 6 entries without an excerpt` となり、`<ref>` である `0001` の `決定` 本文が 1 行も返らない。
  - `go run ./cmd/docdag context 0004 --section 決定` でも同様に `budget: 2000 tokens, 133 used, 3 entries without an excerpt` となり、`<ref>` の抜粋が丸ごと落ちる。
- **コード監査（本リポジトリ）**:
  - `internal/brief/brief.go#L286-L308` の `applyBudget` は `b.entries()` 先頭の `&b.Ref` にも `e.Excerpt = ""` を適用し、`#L310-L312` の `tokens(s)` は `len(s)`（バイト長）を使用している。
  - `internal/render/context.go#L34-L37` と `#L124-L127` には `--budget 0` への誘導が無い。
  - `internal/brief/brief.go#L29-L31` のコメントが明示するとおり、DocDag の予算計測は特定トークナイザの課金一致ではなく、読者へ渡す文章量の上限管理を目的とした軽量近似である。文字幅（狭 1 / 広 2、4 単位あたり 1 トークン）は ASCII を従来値のまま保ちつつ、日本語の過大見積もりを 0.75 トークン/文字から 0.5 トークン/文字へ是正できる。

## 検討した代替案

- **既定予算（`DefaultBudget`）を 2000 から大幅に引き上げる（例: 8000）** — `--section` を指定しない通常の `context` 呼び出しでも隣接ノードの抜粋が大量に入ってコンテキストウィンドウを圧迫する。また、8000 を超える長大なセクションに対して「1 トークン超過で丸ごと空になる」構造問題がそのまま残るため不採用とした。
- **実トークナイザ（tiktoken 等の BPE ライブラリ）を組み込む** — モデルごとに語彙表が異なり、単一バイナリの CLI に大規模な語彙データと外部依存を持ち込む割に、複数 LLM（Claude / Gemini / GPT 等）を相手にする DocDag では単一モデルの厳密トークン数に合わせる意味が薄い。依存ゼロで O(n) のルーン幅計測を採った。
- **明示的 `--section` では `--budget` を無視して常に全文を返す** — 呼び出し元が明示的に `--budget 400` 等を指定して出力長を制約したい契約を破り、極端に長いセクションでエージェントのコンテキストを溢れさせる恐れがある。予算上限を尊重しつつ切り詰め＋`--budget 0` 案内で救済する設計を採った。

## 影響とトレードオフ

- **得るもの** — `docdag context <ref> --section <見出し>` で要求したセクションが空で返ることが無くなり、予算内に収まる先頭部分と `--budget 0` による全量取得手順が常に得られる。日本語・CJK コーパスで過度に早く予算切れする現象も緩和される。
- **失うもの・注意点** — 切り詰め位置がコードフェンスや Markdown 表の途中になる場合、Markdown としては不完全な断片になりうる。末尾の切り詰めマーカーで途中終了と `--budget 0` を明示することで、読者・エージェントが完全な本文と誤認するリスクを抑える。
- **トークン計数値の変動** — 文字幅ベースの `tokens(s)` により、非 ASCII を含むコーパスでは `budget.used` の数値が従来より小さく計算される（ASCII のみのコーパスでは完全一致）。日本語コーパスの既存テストで `budget.used` の厳密値を固定している場合は期待値の更新が必要になる。
- **JSON 互換性** — `Entry.truncated` は `omitempty` 付きの追加フィールドであり、`truncated` を知らない既存パーサを壊さない。

## 関連ADR

- [[0010]] — `docdag context` の既定抜粋フォールバックと明示的 `--section` の区別を導入した。本 ADR は非明示時の挙動をそのまま維持する。
- [[0011]] — D1 で明示的 `--section` 時の `<ref>` へ `FullSection` を導入し、予算超過時は省略して `budget:` 行で通知するトレードオフを置いた。本 ADR はそのトレードオフを「落とさず切り詰め＋`--budget 0` 案内＋文字幅ベース見積もり」へ改訂する。
