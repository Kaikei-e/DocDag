---
title: {{ printf "%q" .Title }}
status: {{ .Status }}
date: {{ .Date }}
{{ if .EdgeBlock }}{{ .EdgeBlock }}{{ else }}# depends-on: ["NNNN"]   # rests on these records; omit the key when there are none
# supersedes: ["NNNN"]   # replaces these records; omit the key when there are none
{{ end }}---

# {{ .ID }}: {{ .Title }}

## コンテキスト

<この決定が必要になった背景。前提条件・制約・満たすべき要件。>

## 決定

<何をどうすることに決めたか。簡潔に、断定形で。>

## 根拠（調査結果・出典）

<決定を支える事実。一次情報のURLや実測値を併記する。>

## 検討した代替案

<代替案それぞれと、不採用の理由。>

## 影響とトレードオフ

<この決定で得るもの・失うもの・引き受けるリスク・今後の課題。>

## 関連ADR

<参照・影響するADR。`depends-on` / `supersedes` は frontmatter に宣言し、ここでは [[NNNN]] で言及する。なければ「なし」。>
