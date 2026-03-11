# entireio-local

[entire.io](https://entire.io) のセッション履歴をローカルで閲覧するためのビューアです。

> **Note:** このプロジェクトは entire.io とは無関係の個人が作成した非公認のツールです。entire.io の公式プロダクトではありません。

## スクリーンショット

![entireio-local viewer](docs/screen1.png)

## 概要

entire.io のオンライン版では GitHub 連携が必須ですが、AI セッションの履歴を確認するだけであれば Git リポジトリのデータから直接読み取ることができます。このツールは、ローカルの Git リポジトリから entire.io のチェックポイントデータを読み取り、ブラウザ上で閲覧できるようにします。

## 機能

- ブランチ・コミット一覧の表示
- AI セッションのメタデータ表示（トークン使用量、変更ファイル一覧など）
- トランスクリプト（会話履歴）の閲覧
- コミット差分（unified diff）の表示
- 複数フォーマット対応（Claude Code JSONL、OpenCode JSON、Gemini JSON）
- working tree に影響しない bare clone による安全な読み取り

## 技術スタック

- **バックエンド:** Go（外部依存なし）
- **フロントエンド:** HTML / CSS / Vanilla JS（フレームワークなし）
- Git CLI を利用してリポジトリデータを読み取り

## 使い方

```bash
cd viewer
go run .
```

ブラウザで `http://localhost:8080` を開きます。

## ライセンス

MIT
