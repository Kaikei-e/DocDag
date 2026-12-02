---
title: "JSON 出力はすべて版付きにし、query/resolve は opt-in の --envelope で包む（公開 Go API は広げない）"
status: accepted
date: 2026-12-02
depends-on: ["0005", "0006", "0010", "0011"]
---

# 0017: JSON 出力はすべて版付きにし、`query`/`resolve` は opt-in の `--envelope` で包む（公開 Go API は広げない）

## コンテキスト

DocDag は CLI の全サブコマンドで `--format json` を備えているが、コード監査の結果、出力スキーマのバージョニングと実行メタデータ（`preset_version`・`as_of`・`at`）の付与に 3 種類の不揃いが残っていることが判明した。

| 分類 | コマンド / モード | 現行実装と状態 |
| --- | --- | --- |
| 版付きオブジェクト（6 種） | `validate`（版 2）、`context`（版 2）、`lint`（版 1）、`diff`（版 1）、`prime`（版 1）、`new --dry-run`（版 1） | `schema_version` を持ち、`new --dry-run` 以外は `preset_version`・`as_of`・`at` もヘッダに載せている |
| 版なしオブジェクト（6 種） | `stats`、`stats --fields`、`export --format json`、`new`、`new --fixture`、`prime --hint` / `--hint-command` | オブジェクト形式だが `schema_version` が無い。`export --format json` は `--at` を受け取る（`cmd/export.go#L37`）のに `at` を出力せず、`stats --fields` も `--at` を受け取る（`cmd/stats.go#L78`）のに `at` を出力しない |
| 裸の JSON 配列（2 種） | `query`、`resolve` | トップレベルが配列のため、`schema_version` や [[0005]] の `as_of` / `at` ヘッダを置く場所が無い。さらに `resolve` は `internal/render` を通さず `cmd/resolve.go#L64-L93` で JSON エンコードを直書きしている |

同時に、機械連携の境界をどこに置くかという設計判断がある。[[0006]] は Go の公開 API を `config`・`model`・`lint.Check` のみに限定し、外部ハーネスがすでに CLI 出力へ依存していることを記録した。実際、現在の主要利用者である Alt（`scripts/altharness`・`alt-backend`）も Plecto（Rust 実装）も DocDag を Go パッケージとして import しておらず、Alt の `adr-preflight` ハーネスは `docdag query --binding --format json` の出力を裸の JSON 配列として直接パースしている。また Antigravity の `PostToolUse` フック（`scripts/agy-post-tool.sh#L138-L166`）は `docdag prime --if-present --hint` / `--hint-command` の JSON 出力を `jq` で読んでいる。

したがって、既存コンシューマを壊さずに JSON 出力全体を版付き契約へ統一する道筋と、公開 Go API を広げない境界を明文化する必要がある。

## 決定

機械連携の契約面を CLI の JSON 出力に固定し（公開 Go API は [[0006]] の範囲から広げない）、すべてのオブジェクト形式 JSON 出力へ `schema_version` と該当ヘッダを加法的に追加したうえで、`query` / `resolve` には opt-in の `--envelope` フラグを導入する。

### D1. CLI の JSON を機械契約とし、公開 Go API は広げない

- 他言語ツール・CI ハーネス・エディタ／エージェントフックを含むすべての機械連携の契約は、CLI の `--format json` 出力（および終了コード）とする。
- Go の公開パッケージと安定 API の境界は [[0006]] のまま維持する（`config`・`model`・`lint.Check`）。`internal/parse`・`internal/graph`・`internal/brief` を公開パッケージへ昇格させない。

### D2. オブジェクト形式の全 JSON 出力に `schema_version` と評価メタデータを付与する

- 版を持たなかった 6 種のオブジェクト出力すべてに `schema_version`（初期値 `1`）を追加する。
  - `stats`（`internal/render/report.go#L396-L408`）
  - `stats --fields`（`internal/render/report.go#L440-L453`）
  - `export --format json`（`internal/render/render.go#L52-L55`）
  - `new`（`internal/render/report.go#L294-L300`）
  - `new --fixture`（`internal/render/lint.go#L133-L142`）
  - `prime --hint` / `prime --hint-command`（`internal/render/prime.go#L60-L66`・`L174-L179`）
- 各コマンドが実際に評価する実行メタデータ（`preset_version`・`as_of`・`at`）も、`render.Header`（`internal/render/report.go#L30-L34`）と同じ省略規約（`omitempty`）で載せる。たとえば `export --format json` と `stats --fields` は `--at` 指定時に `at` を出力し、`stats`・`export`・`stats --fields` はプリセット使用時に `preset_version` を出力する。
- 変更は**加法的なキー追加のみ**とする。既存のキー名・値型・ネスト構造は変更しないため、既存の `jq` フィルタや構造体デコーダと後方互換である。

### D3. `query` と `resolve` は既定の裸配列を維持し、`--envelope` を opt-in で提供する

- `docdag query --format json` と `docdag resolve --format json` の既定出力は、既存のコンシューマとの互換性を守るため裸の JSON 配列のまま維持する。あわせて `cmd/resolve.go#L64-L93` の直書きエンコードを `internal/render` 側へ移し、JSON 出力契約を 1 パッケージに集約する。
- `query` と `resolve` に bool フラグ `--envelope` を追加する。
  - `--envelope` は `--format json` と同時に指定したときのみ有効とし、他の形式（`text` 等）と併用した場合は exit 2（usage error）で拒否する。
  - `--format json --envelope` の出力は、既存の配列要素を `results` に収めた版付きオブジェクトとする。
    ```json
    {
      "schema_version": 1,
      "preset_version": 3,
      "as_of": "2026-12-02",
      "at": "origin/main",
      "results": []
    }
    ```
    `preset_version`・`as_of`・`at` は該当値がある場合のみ出力する（`omitempty`）。
- 既定出力を裸配列からエンベロープへ切り替えるのは、文書化された 1.0 メジャーリリースでの破壊的変更としてのみ行う。既定形を切り替える環境変数は導入しない。

## 根拠（調査結果・出典）

- **コード監査（本リポジトリ）**
  - 版付き出力 6 種: `validate`（`internal/render/report.go#L16`・`L37-L44`、版 2）、`context`（`internal/brief/brief.go#L20`・`L106-L120`、版 2）、`lint`（`internal/render/lint.go#L13`・`L22-L30`、版 1）、`diff`（`internal/render/diff.go#L15`・`L20-L29`、版 1）、`prime`（`internal/render/prime.go#L11`・`L36-L56`、版 1）、`new --dry-run`（`internal/render/report.go#L311`・`L316-L322`、版 1）。
  - 版なしオブジェクト 6 種: `stats`（`internal/render/report.go#L396-L408`、`cmd/stats.go#L66`）、`stats --fields`（`internal/render/report.go#L440-L453`、`cmd/stats.go#L48-L50`・`L78`）、`export --format json`（`internal/render/render.go#L52-L55`・`L122-L141`、`cmd/export.go#L37`・`L100-L101`）、`new`（`internal/render/report.go#L294-L300`）、`new --fixture`（`internal/render/lint.go#L133-L142`、`cmd/lint.go#L238`）、`prime --hint` / `--hint-command`（`internal/render/prime.go#L60-L66`・`L174-L179`）。
  - 裸配列 2 種: `query`（`internal/render/record.go#L175-L183`、`cmd/query.go#L131`・`L169`）および `resolve`（`cmd/resolve.go#L64-L93`）。
  - フック側の消費実態: `scripts/agy-post-tool.sh#L138-L166` は `PrimeHint` JSON から `.path` / `.command` / `.hint` を読み取るため、`schema_version` の加法的追加で壊れない。
- **利用実態と既存契約**: [[0006]] のコンテキストで外部ハーネスが `query --binding` の JSON に依存していることが記録されており、Alt（`scripts/altharness`・`alt-backend`）と Plecto（Rust）はいずれも DocDag を Go ライブラリとして import せず CLI 経由で利用している。Alt の `adr-preflight` は `docdag query --binding --format json` を裸の配列としてパースする。
- **時点メタデータの一貫性（[[0005]] D5・D6）**: [[0005]] はすべての出力 JSON ヘッダに `as_of`（および `--at` によるリビジョン）を含める方針を定めており、本決定は `export`・`stats --fields`・`query --envelope`・`resolve --envelope` に残っていた欠落を埋める。

## 検討した代替案

- **`query` と `resolve` の既定 JSON 出力を今すぐオブジェクト形式へ切り替える** — 却下。Alt の `adr-preflight` ハーネスや `docdag query --binding --format json | jq '.[]'` を使う既存スクリプトが一斉に壊れる。実運用中のハーネスを予告なく破壊する損失の方が大きく、opt-in の `--envelope` で移行期間を確保して 1.0 で既定を切り替える方が安全である。
- **公開 Go API を `parse` / `graph` / `brief` まで広げる** — 却下。Alt も Plecto も Go import を必要としておらず、実際のコンシューマが存在しない。1.0 到達前にグラフ内部表現やブリーフ構築 API を外部契約として固定すると、今後の表現拡張やリファクタリングの自由度を不当に失う。
- **環境変数（例: `DOCDAG_JSON_ENVELOPE=1`）で `query` / `resolve` の出力形を切り替える** — 却下。コマンドライン文字列だけでは出力形が判別できなくなり、CI ログやバグ報告の再現性を損なう隠れた状態を生む。出力契約の切替は明示的な `--envelope` フラグに限定する。

## 影響とトレードオフ

- **得るもの**: DocDag の全オブジェクト形式 JSON 出力が一貫して `schema_version` と該当する実行メタデータ（`preset_version`・`as_of`・`at`）を備え、スキーマ進化と再現性検証の土台が揃う。新しいコンシューマは `query --format json --envelope` / `resolve --format json --envelope` で版付き契約を今すぐ採用でき、既存の裸配列コンシューマも壊れない。
- **1.0 までの二重出力形**: `query` と `resolve` は 1.0 まで裸配列と `--envelope` の 2 経路を保守する必要がある。ただし両者は同一のレコード配列をそのまま包むだけの差であり、`resolve` を `internal/render` へ集約することで保守コストは小さく抑えられる。
- **非 Go・Go 共通のプロセス起動コスト**: 公開 Go API を広げないため、Go 製ツールであってもグラフ問い合わせは CLI 呼び出しになる。ただし DocDag の解析・問い合わせは数百〜千文書規模でもミリ秒〜数十ミリ秒で完了するため、言語非依存の契約を 1 本に保つ利点が上回る。
- **厳格な JSON デコーダへの注意**: `stats`・`export`・`new`・`prime --hint` に `schema_version` 等が追加されるため、未知フィールドを拒否する設定（例: Go の `DisallowUnknownFields`）で読んでいるコンシューマがあれば更新が必要になる。通常の JSON パーサや `jq` では後方互換である。

## 関連ADR

- [[0005]] — `as_of` と `--at` を導入し、すべての JSON 出力ヘッダへ再現性メタデータを載せる方針を定めた。本決定は `export`・`stats --fields`・`query --envelope`・`resolve --envelope` でその欠落を解消する。
- [[0006]] — 公開 Go API を `config`・`model`・`lint.Check` に限定した。本決定はこの境界を維持し、機械連携の主契約を CLI の版付き JSON に置く。
- [[0010]] — `docdag prime`（`schema_version: 1`）と `--hint` および Antigravity フックでの JSON 消費を導入した。本決定は `prime --hint` にも `schema_version` を揃える。
- [[0011]] — `docdag context` の `schema_version: 2` 契約を維持しつつ `prime --hint-command` を追加した。本決定は `--hint-command` にも `schema_version` を付与し、CLI JSON 契約全体の一貫性を完成させる。
