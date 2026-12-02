---
title: "--at <rev> はそのリビジョン自身のスナップショット（本文・docdag.yaml・未管理ファイル・既定 as-of 日）だけで評価する"
status: accepted
date: 2026-12-02
depends-on: ["0005", "0007", "0008"]
---

# 0012: `--at <rev>` はそのリビジョン自身のスナップショット（本文・`docdag.yaml`・未管理ファイル・既定 as-of 日）だけで評価する

## コンテキスト

[[0005]] D6 は、transaction time として `--at <rev>` を導入し、`validate`・`query`・`resolve`・`context`・`stats`・`lint --corpus`・`diff` が指定リビジョン `<rev>` の文書集合を評価できるようにした。`--at <rev>` と `--as-of <date>` を独立に組み合わせれば「リビジョン `<rev>` 時点のコーパスが `<date>` 時点で何を効力ありと述べていたか」という bitemporal な問い合わせが成立する。

しかしコード監査の結果、現行の `--at <rev>` 経路には作業ツリーおよび `HEAD` の状態が 4 箇所から漏れ込んでおり、スナップショットとしての独立性が壊れていた。

1. **文書本文の作業ツリー再読込**: `loadCorpusAt`（`cmd/asof.go#L176-L204`）は `<rev>` を一時ツリーへチェックアウトしてパースした直後、`parse.Localize`（`cmd/asof.go#L197`）で各文書の `Path` をリポジトリ相対パスへ書き換える。続く `buildNode`（`internal/graph/graph.go#L177-L210`）はパース済みの `doc.Body`・`doc.BodyLine`（`internal/parse/parse.go#L372-L384`）を捨てて `model.Node` を構築する。その結果、後段の `brief`（`internal/brief/brief.go#L264-L281` の `entry`）と `sections:` 検査（`internal/graph/sections.go#L35-L44` の `CheckSections`）が `os.ReadFile(n.Path)` で作業ツリーを再読込する。これにより、`context --at <rev>` は作業ツリーの本文を出力し（作業ツリーで削除・改名された文書では読み込みエラー）、`validate --at <rev>` は `<rev>` に存在した見出しが作業ツリーで削られていると `missing_section` を誤報告し、作業ツリーで削除された文書は見出し検査を無音でスキップする（`internal/graph/sections.go#L36-L38`）。
2. **未管理ファイル走査の作業ツリー参照**: `CheckUnmanaged`（`internal/graph/check.go#L749-L774`、`Check` の `internal/graph/check.go#L700` から呼ばれる）は作業ツリーの `cfg.Dir` を直接走査するため、作業ツリーに置かれた未管理ファイルが `validate --at <rev>` の `unmanaged_file` 所見（[[0007]]）として混入する。
3. **`docdag.yaml` の作業ツリー参照**: `loadCorpus`（`cmd/asof.go#L129-L156`）は `--at <rev>` が指定されていても `effectiveConfig(cmd)`（`cmd/asof.go#L130`、`cmd/root.go#L109-L142`）で作業ツリーの `docdag.yaml` を読む。後から追加された `sections:`（[[0008]]）や `structural:`（[[0007]]）が過去リビジョンへ遡及適用され、そのリビジョン当時には存在しなかった規則で検証が落ちる。
4. **既定 as-of 日の `HEAD` 固定**: `asOfCommitted`（`cmd/asof.go#L61-L108`）は `headDay()` で常に `repo.CommitterDate("HEAD")`（`cmd/asof.go#L99`）を使うため、過去の `<rev>` を検証するときも `HEAD` のコミッタ日付で `period:` や `sunset` が評価される。

同じ過去リビジョン `<rev>` に対する評価結果が、現在の作業ツリー編集や `HEAD` の進行によって変わる状態は、[[0005]] の再現性要件および [[0007]] の fail-closed 原則に反する。

## 決定

**`--at <rev>` は作業ツリーや `HEAD` の状態を参照せず、`<rev>` 自身のスナップショット（本文・`docdag.yaml`・未管理ファイル・既定 as-of 日）だけで評価する。**

### D1. 文書本文はパース時に一度だけ読み、`model.Node` に保持して再読込を廃止する

- `model.Node`（`model/model.go#L117-L130`）に本文文字列とその開始行番号（`parse.Document` がすでに保持している `Body` と `BodyLine`、`internal/parse/parse.go#L46-L50`）を持たせ、`buildNode`（`internal/graph/graph.go#L177-L210`）でそのまま転記する（JSON 出力からは除外し、既存の JSON スキーマ互換を保つ）。
- `internal/brief/brief.go#L264-L281` の `entry` および `internal/graph/sections.go#L35-L44` の `CheckSections` は `os.ReadFile(n.Path)` を行わず、`model.Node` が保持する本文と開始行番号を直接読む。
- これにより、`--at <rev>` だけでなく作業ツリー実行時もファイルの二重読み込みが無くなり、`corpus`（`cmd/asof.go#L114-L125`）が抜粋出力のために一時ツリーをロード後に保持し続ける必要もなくなる。

### D2. `--at <rev>` 時の未管理ファイル検査はチェックアウト済みツリーを走査する

- `--at <rev>` で実行したとき、`CheckUnmanaged`（`internal/graph/check.go#L749-L774`）は作業ツリーの `cfg.Dir` ではなく `<rev>` からチェックアウトした一時ツリー配下の管理ディレクトリを走査し、報告パスは一時ツリーのルートに対して相対化する。
- 作業ツリーに存在する未管理ファイルや削除済みファイルが `<rev>` の検査結果へ漏れ込まないようにする。

### D3. `--config` 未指定の `--at <rev>` は `<rev>:docdag.yaml` を解決する

- `--config` が明示されていない場合、`--at <rev>` は作業ツリーではなく `<rev>` のリポジトリルートにある `docdag.yaml`（`<rev>:docdag.yaml`）を読んで設定を解決する。
- `<rev>` に `docdag.yaml` が存在しない場合（DocDag 導入前のリビジョン等）は、作業ツリーの設定へフォールバックし、その旨を stderr に 1 行注記する。終了コードの意味（0/1/2/3）は変えない。
- `<rev>:docdag.yaml` が存在するが構文・定義が不正な場合は、[[0007]] に従い exit 3 で fail-closed に失敗させる。
- `--config <path>` が明示された場合は常にその設定ファイルが優先される（現行ルールで過去スナップショットを検査したい利用者のための明示的脱出口）。

### D4. `--at <rev>` 時の既定 as-of 日は `<rev>` のコミッタ日付にする

- `--at <rev>` が指定され、かつ `--as-of` および環境変数 `DOCDAG_AS_OF` が明示されていない場合（`cmd/asof.go#L67-L85`）、既定の as-of 日は `HEAD` のコミッタ日付ではなく `<rev>` 自身のコミッタ日付とする。
- `--as-of`（または `DOCDAG_AS_OF`）が明示された場合は常にその日付が優先され、[[0005]] D6 の bitemporal な問い合わせ（`--at <rev> --as-of <date>`）を維持する。

### D5. `diff` は引き続き両側をターゲット側設定で比較する

- `docdag diff <base>`（`cmd/diff.go#L27-L48`）は、基準側 `<base>` とターゲット側（作業ツリーまたは `--at <rev>`）の両方をターゲット側の `config.Config` で読み込み・比較する現行挙動を維持する。
- `diff` の責務は 2 時点間の文書・型付き辺・binding 集合の差分を単一の基準で報告することであり、設定ファイル自体の規則変更を混ぜると「文書が変わったのか規則が変わったのか」が判別できなくなるためである。

## 根拠（調査結果・出典）

- **コード監査（本リポジトリ）**
  - `cmd/asof.go#L129-L156` の `loadCorpus` は `rev != ""` でも先に `effectiveConfig(cmd)` で作業ツリー設定を解決し、`loadCorpusAt`（`cmd/asof.go#L176-L204`）へ渡していた。
  - `cmd/asof.go#L110-L119` のコメントは「`brief` がディスクから本文を引用するため一時ツリーを保持する」と書いていたが、実際には `cmd/asof.go#L197` の `parse.Localize(docs, tree.Root())` がすでに `doc.Path` をリポジトリ相対パスへ書き換えており、`internal/brief/brief.go#L266` と `internal/graph/sections.go#L35` は一時ツリーではなく作業ツリーを開いていた。
  - `internal/parse/parse.go#L372-L384` の `readDocument` はパース時点で `doc.Body` と `doc.BodyLine` を計算済みだが、`model/model.go#L117-L130` の `model.Node` に受け皿が無く、`internal/graph/graph.go#L177-L210` の `buildNode` で破棄されていた。
  - `internal/graph/check.go#L700` および `internal/graph/check.go#L749-L774` の `CheckUnmanaged` は作業ツリーの `cfg.Dir` を直接走査していた。
  - `cmd/asof.go#L61-L108` の `asOfCommitted` / `headDay` はリビジョン引数を受け取らず、常に `repo.CommitterDate("HEAD")` を参照していた。
  - `cmd/diff.go#L36-L48` の `runDiff` は `target` の `cfg` を `loadCorpusAt(target.cfg, args[0])` へ渡して両側を同一設定で比較している。
- **本リポジトリ自身の設定履歴（`git show ff973b0:docdag.yaml`）** — コミット `ff973b0` 時点の `docdag.yaml` は `preset: adr`・`dir: docs/ADR`・`id_width: 4`・`references: { dangling: error }` の 5 行のみであり、現行の `docdag.yaml#L1-L14` が持つ `structural: { missing_frontmatter: error }`（[[0007]]）および `sections:`（[[0008]]）は後から追加された。作業ツリー設定のまま `--at ff973b0` を評価すると、当時存在しなかった必須見出し規則等で過去コミットが裁かれる。
- **[[0005]] D5・D6 の不変条件** — 「同じコミットは何度走らせても同じ結果になる」（コミッタ日付への固定）と「`--at <rev>` はそのリビジョン時点のコーパスを読む」という契約を、`--at <rev>` 自身にも一貫適用する。

## 検討した代替案

- **作業ツリーの `docdag.yaml` を使い続ける** — 不採用。後から追加された `sections:` やカスタムルールで過去スナップショットを評価すると、そのリビジョン時点の正当性を再現できない。現行ルールで過去を検査したい場合は `--config docdag.yaml` を明示指定すれば実現できる（D3）。
- **一時ツリーの物理パスを各 `model.Node` に保持して再読込する** — 不採用。パース時と `brief` / `CheckSections` 時の二重読み込みが残り、表示用パスと物理パスの二重管理と、ロード後も一時ツリーを生かし続けるライフサイクル制約が必要になる。パース時にすでに読み込んでいる本文と開始行番号を `model.Node` に残す方が単純で、削除済みファイルによる不整合も構造的に防げる。
- **`<rev>` に `docdag.yaml` が無ければ exit 3 で失敗させる** — 不採用。DocDag 導入以前のリビジョンや `docdag.yaml` を置かない既定プリセット運用期のリビジョンを `--at <rev>` で照会する用途は正当である。作業ツリー設定へのフォールバックと stderr への 1 行注記により、検査を止めずにフォールバック発生を明示できる。

## 影響とトレードオフ

- **得るもの** — `validate --at`・`context --at`・`query --at`・`resolve --at`・`stats --at`・`lint --corpus --at` が作業ツリーの編集・削除や `HEAD` の移動から完全に隔離され、`<rev>` 自身のスナップショットとして決定的に評価される。あわせて通常実行時のファイル二重読み込みも解消される。
- **メモリ使用量の増加** — `model.Node` が全文書の本文をメモリに保持する。標準的な ADR・仕様コーパスでは 1,500 文書あたりおよそ 5〜10 MB 程度（1 文書 3〜7 KB 換算）の増加であり、短命な CLI プロセスとして十分許容できるが、極めて長大な本文を大量に含むリポジトリではピークメモリが増える。
- **`validate --at <old>` の合否変化（意図した振る舞い）** — 過去リビジョンが当時の `docdag.yaml` と当時のコミッタ日付で評価されるようになるため、従来と合否が変わるケースがある。これは「そのリビジョン自身の規則と時点で評価する」という本来の意味への修正である。現行設定で過去リビジョンを検査したい場合は `--config docdag.yaml` を、別の日付で評価したい場合は `--as-of YYYY-MM-DD` を明示すればよい。
- **`diff` の比較スコープ** — D5 により `docdag diff <base>` はターゲット側設定で両側を比較し続ける。設定ファイル自身の変更は `git diff <base> -- docdag.yaml` で確認する役割分担を維持する。

## 関連ADR

- [[0005]] — 有効期間 `period:`、コミッタ日付への既定 as-of 固定（D5）、および transaction time `--at <rev>`（D6）を定めた。本 ADR は `--at <rev>` のスナップショット独立性を本文・設定・未管理ファイル・既定 as-of 日まで完結させる。
- [[0007]] — fail-closed 原則と `unmanaged_file` 検査（決定 4）を定めた。本 ADR は `--at <rev>` 下での `CheckUnmanaged` の作業ツリー漏れを解消し、`<rev>:docdag.yaml` 解決時の終了コード契約を維持する。
- [[0008]] — opt-in の `sections:` 検査（`missing_section` / `section_order`）を定めた。本 ADR は `CheckSections` の作業ツリー再読込を廃し、`<rev>` 自身の本文と `<rev>:docdag.yaml` の `sections:` 定義に基づいて評価するようにする。
