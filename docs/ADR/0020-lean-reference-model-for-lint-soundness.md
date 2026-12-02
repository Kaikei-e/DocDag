---
title: "lint の判定意味論を Lean 4 の参照モデルで証明し、生成したベクタを Go のテストで再生する"
status: accepted
date: 2026-12-02
depends-on: ["0001", "0004"]
---

# 0020: `lint` の判定意味論を Lean 4 の参照モデルで証明し、生成したベクタを Go のテストで再生する

## コンテキスト

[[0001]] で式言語を持たない閉じた属性条件語彙（`eq` / `not` / `contains` / `not_contains` / `subset_of`）を定め、[[0004]] でその DNF 展開と有限領域の集合演算による `docdag lint` 層 1（`internal/lint/dnf.go`、`internal/lint/domain.go`）を導入した。`lint` は「この条件を満たす文書は存在しない（UNSAT）」と判定したとき `unsatisfiable_condition` / `unfirable_rule` / `unsatisfiable_projection` の **error** を出し、CI やフックを失敗させる。したがって `lint` にとって最重要な不変条件は **健全性（soundness）**——「UNSAT と報告した連言を満たす文書環境は決して存在しない」こと——であり、実行時評価器（`internal/graph/check.go` の `matchAttr`）と判定意味論が食い違ってはならない。

ところが現行実装のコード監査により、既存のユニットテストが見落としていた次の 3 件の不具合と 1 件の健全性リスクが判明した。

1. **`contradictoryAttrs` の `contains` 分岐が到達不能**: `compareLiterals`（`internal/lint/dnf.go#L104-L107`）はリテラルを `string(kind)` の辞書順で並べるため、`"contains"` は常に `"eq"` より前へ配置される（`litKind` 定数は `internal/lint/dnf.go#L29-L33`、`newConjunct` での整列は `#L173-L177`）。一方、`contradictoryAttrs`（`internal/lint/domain.go#L266-L286`）は `l.kind == litEq` を起点に後続の `c.literals[i+1:]`（`#L272`）しか走査しないため、`other.kind == litContains` の分岐（`#L279-L280`）には一度も到達しない。
2. **DNF 打ち切り時の不健全な `unfirable_rule` 報告**: `expand` / `product`（`internal/lint/dnf.go#L19-L20`・`#L269-L283`）は `maxConjuncts = 64` または `maxDepth = 16` を超えると展開を打ち切って `complete = false` とする。しかし `unitFindings`（`internal/lint/inherent.go#L152-L155`）は `u.complete` を確認せずに `deadUnit`（`unfirable_rule` / `unsatisfiable_projection`）を報告している（対照的に `tautology` は `#L167` で `u.complete` を確認している）。打ち切られた 65 個目以降の連言が充足可能であっても誤って error になる。
3. **大文字小文字畳み込み（case folding）の不一致**: 実行時の `matchAttr`（`internal/graph/check.go#L924-L951`）は全属性比較を `strings.EqualFold` / `containsFold` で大文字小文字無視に評価するが、`contradictoryLiterals`（`internal/lint/domain.go#L183-L198`）は `slices.Contains(c.literals, negated(l))` による構造体完全一致を使うため、大文字小文字が異なる矛盾ペアを見逃す。
4. **互いに素な `subset_of` の誤った矛盾化リスク**: 改善提案の中で、互いに素な `subset_of: [A]` ∧ `subset_of: [B]` を矛盾として報告する案が挙がった。しかし実行時の `matchAttr`（`internal/graph/check.go#L938-L948`）と `Node.AttrList`（`model/model.go#L165-L179`）は、キーが存在して空リスト `[]` を持つ文書に対して任意の `subset_of` を真と評価する。したがって互いに素な `subset_of` を矛盾とみなす変更は **不健全**（実際に発火するルールへの偽陽性 error）になる。

これらは「人間が思いついた例示テスト」だけでは網羅も健全性保証もできない類の欠陥である。[[0001]] の閉じた属性語彙という DocDag 自身の構造を活かし、数学的に健全性を証明した実行可能参照モデルと Go 実装の突合テストを導入する。

## 決定

**`formal/` にコア Lean 4 のみで記述した参照モデルと健全性証明を置き、Lean から生成・コミットした決定的 JSON テストベクタを Go テストで実行時評価器と `lint` 判定器の両方へ再生する。**

1. **コア Lean 4 参照モデル（`formal/`）**:
   - リポジトリ直下に `formal/` Lean 4 プロジェクトを設ける。ツールチェーンバージョンは `lean-toolchain` で固定し、Mathlib・Batteries 等の外部ライブラリには一切依存しない。
   - モデル化対象は DocDag の属性リテラル（`eq` / `not` / `contains` / `not_contains` / `subset_of`）、スカラーまたはリスト値を持つ文書環境（キー欠損・空リスト・大文字小文字畳み込みを含む）、`internal/graph/check.go#L924-L951`（`matchAttr`）に対応する連言評価関数、および `lint` の属性 UNSAT 判定器とする。
2. **機械検査された証明**:
   - **UNSAT 健全性定理（`isUnsat_sound`）**: UNSAT 判定器が真を返す任意の連言 `cs` について、すべての文書環境 `env` で連言の評価結果が偽になることを証明する。
   - **空リスト充足性証人（`subsetOf_disjoint_sat`）**: 互いに素な 2 つの `subset_of` 連言が空リスト `[]` を持つ環境で充足可能であることを証明し、不健全な矛盾規則の混入を型検査レベルで防ぐ。
3. **決定的ベクタ生成と Go 側での再生（Lean 非依存の `go test`）**:
   - `formal/` 内に実行可能ターゲットを置き、属性値・リテラル組み合わせ・大文字小文字差・欠損／空リスト境界を網羅した決定的なテストベクタを `internal/lint/testdata/formal/vectors.json` へ出力してリポジトリにコミットする。
   - Go のテストがこの JSON を読み込み、**実行時評価器（`internal/graph` の `matchAttr`）と `lint` の UNSAT 判定器（`internal/lint`）の双方**に対して再生し、Lean 参照モデルの期待値と一致することを検証する。これにより通常の `go test ./...` は Lean ツールチェーンを一切必要としない。
4. **パス絞り込みの CI ジョブ**:
   - `formal/**`、`internal/lint/**`、`internal/graph/check.go` が変更されたときのみ実行される CI ジョブを追加する。同ジョブは `elan` を導入して `lake build` で証明を検証し、ベクタを再生成したうえで `git diff --exit-code` によりコミット済み `vectors.json` との完全一致を強制する。
5. **配布バイナリと適用範囲の境界**:
   - 出荷する Go バイナリと `go.mod` の依存関係は一切変更しない。
   - グラフ走査（`via` / `via_inbound`・次数制約）、有効期間（`period:` / `in_force`）、YAML パース、`binding:` 解決は本モデルのスコープ外とする。参照モデルの対象をこれらへ拡張する場合は別途 ADR を起こす。

## 根拠（調査結果・出典）

- **コード監査（本リポジトリ）**:
  - `internal/lint/dnf.go#L29-L33`・`#L104-L107`・`#L173-L177` と `internal/lint/domain.go#L266-L286` の突合により、`contradictoryAttrs` の `litContains` 分岐（`#L279-L280`）が到達不能であることを確認した。
  - `internal/lint/inherent.go#L152-L155` が `u.complete` を検査せず `deadUnit` を返していること（`#L167` の `tautology` と非対称）、および `internal/lint/domain.go#L183-L198` が `internal/graph/check.go#L924-L951` の case folding と不一致であることを確認した。
  - `internal/graph/check.go#L938-L948` と `model/model.go#L165-L179` により、空リスト `[]` がすべての `subset_of` を満たすことを確認した。
- **プロトタイプ実測（`/tmp/docdag-lean-proto`）**:
  - コア Lean 4 のみ 133 行の試作（`DocDagProto.lean`、`leanprover/lean4:v4.36.0`、Mathlib / Batteries 不使用）で `evalAtom` / `evalConj` / `pairConflict` / `isUnsat` を定義し、`pairConflict_sound`・`isUnsat_sound`・`subsetOf_disjoint_sat` の証明が警告ゼロ・約 2.5 秒でビルド完了することを確認した。
- **先行事例の参照（AWS Cedar、Apache-2.0 ライセンス）**:
  - AWS Cedar は実行可能な Lean 4 仕様上で健全性・安全性性質を機械証明し、その仕様を本番 Rust エンジンと差分ランダムテスト（DRT）で突合する手法を実運用している（リポジトリ: <https://github.com/cedar-policy/cedar-spec>、論文: Cutler et al., OOPSLA 2024, <https://arxiv.org/abs/2403.04651>）。DocDag はこの「実行可能 Lean 参照モデル＋機械証明＋実装との差分テスト」という構成パターンのみをクリーンルームで採用し、モデル・証明・ベクタ生成器はすべて DocDag 固有の属性語彙に対して独立に設計する。

## 検討した代替案

- **Go のプロパティテスト／ファズテストのみに留める** — 既存の不具合の多くはランダム入力でも見つけられるが、サンプル試験では「すべての環境で矛盾する（`∀ env`）」という健全性は証明できず、設計者自身が誤った規則（互いに素な `subset_of` の矛盾化など）をオラクル側にも書いてしまう誤りを防げない。単独策としては不採用とし、Lean の証明と組み合わせてベクタ再生する方式を採った。
- **Mathlib / Batteries を導入する** — 数 GB 規模の依存とキャッシュ構築コストが CI に乗り、今回モデル化する有限属性意味論に対して完全に過剰である。コア Lean 4 のみで 133 行・2.5 秒でビルドできることが実測済みのため不採用とした。
- **TLA+ や Alloy を使う** — 有限スコープのモデル検査であり、全称命題としての健全性証明を与えず、Go テストへ流し込む決定的 JSON ベクタ生成器の構築も自然ではないため不採用とした。
- **Gobra などで Go コードを直接検証する** — Go ソース全体へ重い仕様注釈を埋め込む必要があり、本リポジトリが使う Go のジェネリクス／スライス標準ライブラリ周辺での成熟度も十分ではない。独立した薄い参照モデル＋ベクタ再生の方が保守コストが低い。
- **エンジン全体（グラフ走査・有効期間・YAML パーサ・`binding:` 解決）を一括形式化する** — 形式化コストが保守価値を大きく上回る。最も健全性バグが集中し、かつ [[0001]] により閉じた小語彙に収まっている属性リテラル意味論にスコープを限定した。

## 影響とトレードオフ

- **得るもの** — `lint` の UNSAT 判定に新しい矛盾規則を追加するとき、まず Lean 側で `isUnsat_sound` を通さなければならず、互いに素な `subset_of` のような不健全な規則を構造的に排除できる。また、実行時評価器と `lint` 判定器が同一の決定的ベクタで常時突合されるため、case folding やソート順のような実装の乖離を `go test` で即座に検知できる。
- **失うもの・追加コスト** — `internal/lint` の属性判定や `internal/graph/check.go` の `matchAttr` を変更する際は、`formal/` のモデル更新と `vectors.json` の再生成が必要になる。パス絞り込み CI により関連変更時のみ `elan` / `lake build` が走るため、無関係な PR のビルド時間は増えない。
- **引き受ける残余リスク** — Go 実装と Lean モデルの等価性は「有限個の決定的ベクタの再生」で担保しており、Go 実装そのものの機械検証ではない（たとえば DNF 展開の打ち切りバグ `u.complete` や `contradictoryAttrs` の走査順は、対応するベクタと Go 単体テストの組み合わせで押さえる必要がある）。また、スコープ外のグラフ走査や有効期間については従来どおり Go テストと [[0007]] のルールカバレッジテストで品質を担保する。

## 関連ADR

- [[0001]] — 式言語を導入せず固定の属性条件語彙に閉じた設計。本 ADR のコア Lean 4 による小規模な参照モデルと健全性証明は、この閉じた語彙の直接の見返りである。
- [[0004]] — DNF 展開と有限領域の集合演算による `docdag lint` 層 1 を定めた。本 ADR はその属性矛盾判定の健全性を形式モデルで裏付け、実行時評価器との乖離を防ぐ。
