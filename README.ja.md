# KNOTIA

**Beyond Protocol Boundaries.**  
**One Platform. Every Protocol.**

KNOTIA は、独立した分散型ソーシャルプラットフォームです。独自のアカウント・ソーシャルグラフ・投稿・フェデレーションプロトコル（KNP）を持つ「ひとつの SNS」として動作しながら、ActivityPub（Mastodon / Misskey / Pleroma）、Nostr、AT Protocol（Bluesky）など異なるプロトコルとも相互接続します。

[English README](README.md)

> **ステータス:** 初期基盤フェーズ（v0.1）。コアデータモデル、Capability Manager、HTTP API、Adapter インターフェースを実装・テスト済みです。ActivityPub / AT Protocol の Adapter は公開サーバーに対する読み取り操作に対応しています。書き込み・配信（HTTP Signatures、Relay への投稿、PDS への書き込み）と KNP フェデレーションはロードマップ上でこれから実装します。[docs/roadmap.md](docs/roadmap.md) を参照してください。

---

## KNOTIA が目指すもの

- **独自の SNS ネットワーク** — ネイティブアカウント、ネイティブ投稿、独自フェデレーション（KNP）。
- **他のネットワークとの橋渡し** — Cross Follow / Reply / Like / Reaction / Repost。
- **プロトコル非依存のコア** — 外部プロトコルはすべて、対応機能を明示する Adapter として接続。
- **プライバシー優先** — 変換先プロトコルが公開範囲を表現できない場合、黙って公開範囲を広げず転送を拒否する。

## 設計原則

1. **Protocol Agnostic** — 特定プロトコルに依存しない。
2. **Identity Sovereignty** — 外部アカウントは KNOTIA アカウントの別名ではなく、所有証明を通じて関連付けられる独立したアイデンティティ。
3. **Federation First** — 単一の中央サーバーを必須にしない。
4. **Interoperability** — プロトコルの違いを越えて交流する。
5. **Privacy by Design** — 公開範囲や秘密情報を安易に変換しない。
6. **Extensibility** — 新しいプロトコルを Adapter として追加できる。

## アーキテクチャ概要

```
Clients (Web / Desktop / Mobile / Third-party)
        │
        ▼
KNOTIA API (REST + WebSocket)
        │
        ▼
KNOTIA Core (Identity / Social Graph / Post / Interaction / Notification / Media / Moderation)
        │
        ▼
Interoperability Layer
  Identity Resolver · Object Mapper · Activity Router · Capability Manager · Delivery Queue
        │
        ├── KNP (KNOTIA Network Protocol)
        ├── ActivityPub Adapter
        ├── Nostr Adapter
        └── AT Protocol Adapter
```

詳細は [docs/architecture.md](docs/architecture.md) を参照してください。

## リポジトリ構成

```
knotia/
├── README.md / README.ja.md
├── LICENSE                     AGPL-3.0
├── docs/                       manifesto, architecture, roadmap, glossary
├── specifications/             core / federation (KNP) / interoperability 仕様
├── server/                     Go コア + HTTP API（モジュラーモノリス）
├── adapters/                   activitypub, nostr, atproto
├── web/                        SvelteKit Web クライアント
├── sdk/                        TypeScript クライアント SDK
└── scripts/                    開発補助（公開ミラー同期など）
```

## クイックスタート（開発）

必要環境: Go 1.24+ / Node.js 20+

```bash
# 1. API サーバーをデモデータ付きで起動（シミュレートされた連合データ）
go run ./server/cmd/knotia -demo
# → http://127.0.0.1:8080 で待ち受け

# 2. Web クライアントを起動（別ターミナル）
cd web
npm install
npm run dev
# → http://127.0.0.1:5173
```

主なエンドポイント:

```bash
curl http://127.0.0.1:8080/healthz
curl http://127.0.0.1:8080/api/v1/capabilities
curl http://127.0.0.1:8080/api/v1/timeline
```

### 設定（環境変数）

| 変数 | 既定値 | 説明 |
| --- | --- | --- |
| `KNOTIA_LISTEN_ADDR` | `127.0.0.1:8080` | HTTP 待ち受けアドレス |
| `KNOTIA_DOMAIN` | `social.example` | ローカルハンドルのドメイン（`@user@domain`） |
| `KNOTIA_CORS_ORIGIN` | `http://127.0.0.1:5173` | 許可するブラウザー Origin（`*` で全許可） |
| `KNOTIA_DEMO` | 未設定 | `1` でデモデータを投入 |

## ドキュメント

- [docs/manifesto.md](docs/manifesto.md) — 理念
- [docs/architecture.md](docs/architecture.md) — システムアーキテクチャと設計判断
- [docs/roadmap.md](docs/roadmap.md) — マイルストーン
- [docs/glossary.md](docs/glossary.md) — 用語集
- [specifications/README.md](specifications/README.md) — 仕様書一覧とバージョニング規約

## ライセンス

AGPL-3.0（[LICENSE](LICENSE) を参照）。
