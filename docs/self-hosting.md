# Self-Hosting KNOTIA

KNOTIA は誰でも自分のサーバーで立てられるように設計されています。v0.1 では **Go バイナリ 1 つ** が REST API・KNP（インスタンス間フェデレーション）・ビルド済み Web UI をすべて配信します。HTTPS 終端は Cloudflare Tunnel や Caddy などのリバースプロキシに任せます。

```
Internet (HTTPS)
   │  knotia.example.com
   ▼
Cloudflare Tunnel / Caddy / Nginx
   │  http://127.0.0.1:8787
   ▼
KNOTIA container
   ├── Web UI (SvelteKit static build)
   ├── REST API (/api/v1/*)
   └── KNP (/.well-known/knotia, /knp/v1/*)
```

## 1. Docker Compose（推奨）

必要環境: Docker と Compose プラグイン。

```bash
git clone https://github.com/Keychrom/KNOTIA.git
cd KNOTIA
cp .env.example .env
# .env を編集: KNOTIA_DOMAIN / KNOTIA_INSTANCE_URL / KNOTIA_CORS_ORIGIN を
# 自分の公開ホスト名に合わせる（例: knotia.example.com）
docker compose up -d --build
```

- コンテナは `0.0.0.0:8787` で待ち受け、ホスト側の `${KNOTIA_PORT:-8787}` に公開されます。
- `knotia-data` ボリュームに `/data/knp-key.json`（KNP インスタンス鍵）と `/data/state.json`（アカウント・投稿・セッション等のスナップショット）が保存されます。
- ヘルスチェック: `GET /healthz`。
- ログ: `docker compose logs -f knotia`。
- 最初にブラウザーで開いて「新規登録」したアカウントが、インスタンスの管理者（admin）になります。

HTTPS は前段で終端してください（次の Cloudflare Tunnel またはリバースプロキシ）。ブラウザーで `https://<KNOTIA_DOMAIN>/` を開くと Web UI が表示されます。

> **永続化について（v0.2）:** 状態は `KNOTIA_STATE_FILE`（既定 `var/state.json`、Docker では `/data/state.json`）に JSON スナップショットとして 5 秒ごと＋終了時に原子的に保存されます。このファイルにはパスワードハッシュとトークンハッシュが含まれるため、0600 で扱い、バックアップを公開しないでください。件数が増える本格運用向けの PostgreSQL 対応は今後のバージョンで予定しています。

## 2. Cloudflare Tunnel で公開する

Cloudflare 側でトンネルを作成済みなら、`config.yml` の ingress を KNOTIA に向けます。サンプルは [`deploy/cloudflared/config.example.yml`](../deploy/cloudflared/config.example.yml) にあります。

```yaml
tunnel: <TUNNEL_ID>
credentials-file: /etc/cloudflared/<TUNNEL_ID>.json
ingress:
  - hostname: knotia.example.com
    service: http://127.0.0.1:8787
  - service: http_status:404
```

```bash
cloudflared tunnel login
cloudflared tunnel create knotia
cloudflared tunnel route dns knotia knotia.example.com
cloudflared tunnel --config /etc/cloudflared/config.yml run knotia
```

KNOTIA 側の `.env` は実際の公開ホスト名に合わせます:

```env
KNOTIA_DOMAIN=knotia.example.com
KNOTIA_INSTANCE_URL=https://knotia.example.com
KNOTIA_CORS_ORIGIN=https://knotia.example.com
```

`KNOTIA_INSTANCE_URL` は KNP Discovery（`/.well-known/knotia`）と ActivityPub の Actor URL で広告される URL です。他のインスタンスはこの URL に署名付きリクエストを送るため、**外部から到達可能な HTTPS URL** にしてください。

KNOTIA アカウントは ActivityPub の Actor としても公開されます（v0.3）:

- WebFinger: `https://knotia.example.com/.well-known/webfinger?resource=acct:username@knotia.example.com`
- Actor: `https://knotia.example.com/users/username`（inbox は `/users/username/inbox`）

### RSS / Atom フィード

公開投稿は RSS 2.0 / Atom 1.0 として配信されます（public のみ。unlisted・followers・private は含みません）:

- インスタンス全体: `https://knotia.example.com/feed.xml`（RSS） / `https://knotia.example.com/atom.xml`（Atom）
- ユーザー別: `https://knotia.example.com/users/username/feed.xml` / `.../atom.xml`

Web UI の「フィード」から任意の RSS / Atom フィードを購読できます。プライベートアドレス宛ての購読は既定でブロックされます（ローカルのフィードを購読する場合のみ `KNOTIA_FEEDS_ALLOW_PRIVATE=1`）。

## 3. Caddy / Nginx などのリバースプロキシ

Caddy の例（自動で HTTPS 証明書を取得します）:

```
knotia.example.com {
    reverse_proxy 127.0.0.1:8787
}
```

Nginx の例:

```nginx
server {
    listen 443 ssl http2;
    server_name knotia.example.com;
    # ssl_certificate / ssl_certificate_key ...

    client_max_body_size 32m;

    location / {
        proxy_pass http://127.0.0.1:8787;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

> HTTP Signature 検証は `Host` ヘッダーを含めて署名するため、プロキシは元の `Host` ヘッダーを保持してください（上記設定は保持します）。

## 4. ビルド済みバイナリ / ソースから起動

### 単一バイナリで起動する

```bash
# Web UI をビルド（同梱する静的ファイル）
cd web && npm ci && npm run build && cd ..

# Go サーバーをビルド
go build -o knotia ./server/cmd/knotia

# 起動（web/build を自動検出して配信）
KNOTIA_DOMAIN=knotia.example.com \
KNOTIA_INSTANCE_URL=https://knotia.example.com \
KNOTIA_KNP_KEY_FILE=var/knp-key.json \
./knotia
```

`web/build` が見つからない場合は `KNOTIA_WEB_DIR=/path/to/build` を指定してください。Web を同梱せず API のみでも起動できます。

### 開発モード（ホットリロード）

```bash
# ターミナル 1: API（デモデータ付き）
go run ./server/cmd/knotia -demo

# ターミナル 2: SvelteKit dev server（/api, /knp, /.well-known, /healthz を
# http://127.0.0.1:8787 にプロキシ）
cd web && npm install && npm run dev
# → http://127.0.0.1:5173
```

API のポートを変えた場合は `web/vite.config.ts` の `API_TARGET` を変更するか、`VITE_API_BASE=http://127.0.0.1:<port> npm run dev` を指定します。

## 5. 環境変数

| 変数 | 既定値 | 説明 |
| --- | --- | --- |
| `KNOTIA_LISTEN_ADDR` | `127.0.0.1:8787` | HTTP 待ち受けアドレス（Docker では `0.0.0.0:8787`） |
| `KNOTIA_DOMAIN` | `social.example` | ローカルハンドルのドメイン（`@user@<domain>`） |
| `KNOTIA_INSTANCE_URL` | `http://<listen-addr>` | KNP Discovery で広告する公開ベース URL。本番では `https://<domain>` |
| `KNOTIA_CORS_ORIGIN` | `http://127.0.0.1:5173` | 許可するブラウザー Origin（`*` で全許可） |
| `KNOTIA_WEB_DIR` | `web/build`（存在する場合） | 配信する SvelteKit ビルドのディレクトリ |
| `KNOTIA_KNP_KEY_FILE` | `var/knp-key.json` | Ed25519 インスタンス鍵ファイル。初回起動時に 0600 で生成 |
| `KNOTIA_STATE_FILE` | `var/state.json` | 永続化スナップショットのパス。空文字で無効化（Docker では `/data/state.json`） |
| `KNOTIA_MEDIA_DIR` | `var/media` | アップロード画像（アバター・投稿添付）の保存先（Docker では `/data/media`）。バックアップ対象に含める |
| `KNOTIA_FEEDS_ALLOW_PRIVATE` | 未設定 | `1` でローカル/プライベートネットワークの RSS/Atom フィード購読を許可（既定は SSRF 防止のためブロック） |
| `KNOTIA_ADAPTER_PLUGINS` | 未設定 | 外部 HTTP アダプタプラグイン設定 JSON のパス（カスタムプロトコルの追加。仕様は `specifications/interoperability/adapter-plugins.md`） |
| `KNOTIA_NOSTR_RELAYS` | 既定の公開リレー | Nostr のリレー URL（カンマ区切り）。読み取りと署名済みイベント配信に使用 |
| `KNOTIA_RPID` | `KNOTIA_DOMAIN` | パスキー（WebAuthn）の RP ID。公開ドメインに合わせる |
| `KNOTIA_RP_ORIGINS` | `KNOTIA_INSTANCE_URL` | 許可する WebAuthn Origin（カンマ区切り、例: `https://knotia.example.com`） |
| `KNOTIA_DATABASE_URL` | 未設定 | 任意の PostgreSQL URL。設定時は `knotia_state` テーブルに状態スナップショットを保存（JSON ファイルより優先） |
| `KNOTIA_DEMO` | 未設定 | `1` でデモデータを投入（Docker では `.env` に記載） |
| `KNOTIA_PORT` | `8787` | docker compose のホスト公開ポート（Compose 専用） |

## 6. 2 インスタンスをローカルで連携させる

同じマシンで 2 つの KNOTIA インスタンスを起動し、KNP で実際に投稿・フォロー・リアクションを交換できます。ローカル（`127.0.0.1` / `localhost`）宛ては自動的に `http://` で接続します。

```bash
# インスタンス A（ポート 8787）
KNOTIA_LISTEN_ADDR=127.0.0.1:8787 \
KNOTIA_DOMAIN=127.0.0.1:8787 \
KNOTIA_INSTANCE_URL=http://127.0.0.1:8787 \
KNOTIA_KNP_KEY_FILE=var/key-a.json \
go run ./server/cmd/knotia

# インスタンス B（ポート 8788、別ターミナル）
KNOTIA_LISTEN_ADDR=127.0.0.1:8788 \
KNOTIA_DOMAIN=127.0.0.1:8788 \
KNOTIA_INSTANCE_URL=http://127.0.0.1:8788 \
KNOTIA_KNP_KEY_FILE=var/key-b.json \
go run ./server/cmd/knotia
```

```bash
# アカウント作成
curl -X POST http://127.0.0.1:8787/api/v1/accounts -H 'Content-Type: application/json' \
  -d '{"username":"alice","display_name":"Alice"}'
curl -X POST http://127.0.0.1:8788/api/v1/accounts -H 'Content-Type: application/json' \
  -d '{"username":"bob","display_name":"Bob"}'

# B の Bob が A の Alice をフォロー（knotia: プレフィックスで KNP を使う）
curl -X POST http://127.0.0.1:8788/api/v1/follows -H 'Content-Type: application/json' \
  -d '{"account_id":"<bob のアカウント ID>","target":"knotia:@alice@127.0.0.1:8787"}'

# A の Alice が投稿すると B のタイムラインに届く
curl -X POST http://127.0.0.1:8787/api/v1/posts -H 'Content-Type: application/json' \
  -d '{"account_id":"<alice のアカウント ID>","content":"Hello from instance A!"}'
curl http://127.0.0.1:8788/api/v1/timeline
```

Docker で同じホストに 2 インスタンス目を立てる場合、コンテナ内の `127.0.0.1` はコンテナ自身を指すため、ループバック URL での相互連携には向きません。ローカル連携テストは上記のようにホスト上で Go バイナリを直接起動するのが確実です（Docker 同士で連携させる場合は、同じ Docker ネットワークに入れてサービス名で相互到達させてください）。

## 7. 運用メモ

- **ドメインは最初に決める:** ハンドル（`@user@domain`）、KNP の keyId（`https://<domain>/knp/v1/keys/main`）、将来の ActivityPub の Actor ID / WebFinger はすべてドメインに紐づきます。ActivityPub では Actor のドメインを後から変更できない（フォロー関係や投稿の参照が壊れる）ため、本番で使うドメインは連合を始める前に確定してください。テスト用ドメインで作ったアカウントや連合関係は、本番ドメインへそのまま移行できません。ドメインを変更した場合は KNP 鍵も作り直し（`KNOTIA_KNP_KEY_FILE` を新しいファイルに）、相手インスタンスからは新しいインスタンスとして見えます。
- **鍵の管理:** `knp-key.json` はインスタンスの署名鍵です。バックアップし、公開しないでください。鍵のローテーションは管理画面の「連合ポリシー」タブ（または `POST /api/v1/admin/knp/rotate-key`）から行えます。旧公開鍵は猶予期間（既定 7 日）中も検証に使われ、期限後に無効になります。鍵ファイルには新しい秘密鍵と旧公開鍵（`previousKeys`）が保存されます。
- **`KNOTIA_INSTANCE_URL` と `KNOTIA_DOMAIN`:** 公開 URL と一致させてください。ずれていると、相手インスタンスからの署名検証や返信の配送先解決に失敗します。
- **タイム同期:** KNP は HTTP Signature の `Date` を 5 分以内に制限します。サーバーの時計を NTP で同期してください。
- **認証について（v0.2）:** ユーザー名＋パスワード認証、セッション（HttpOnly cookie / Bearer）、API トークン、最初のアカウントの admin 化を実装しました。書き込み API は認証とアカウント所有権が必須です。読み取り系 API（タイムライン・検索・プロフィール・KNP Discovery など）は公開のままです。パスキー（WebAuthn）とログイン試行のレート制限を実装済みです。パスキーは `KNOTIA_RPID`（既定 `KNOTIA_DOMAIN`）と `KNOTIA_RP_ORIGINS`（既定 `KNOTIA_INSTANCE_URL`）で設定します。HTTPS 終端（Cloudflare Tunnel 等）では `X-Forwarded-Proto: https` が届くため、セッション cookie に `Secure` が付きます。
- **デモデータ:** `KNOTIA_DEMO=1` で起動すると、デモアカウント `suiren` / パスワード `knotia-demo` が作成されます（`state.json` に既にアカウントがある場合は追加されません）。本番では設定しないでください。
- **リレー設定（管理画面）:** 管理画面の「リレー」タブから、Nostr リレー（`wss://…`）、ActivityPub リレー（リレー Actor の URL）、AT Protocol の AppView / リレー URL を追加・有効化・無効化・削除できます。設定は状態スナップショットに保存され、再起動後も維持されます。Nostr リレーを1件も登録していない場合は `KNOTIA_NOSTR_RELAYS`（未設定なら既定リレー）を使用します。ActivityPub リレーには public 投稿のみが配送され、unlisted 以下の公開範囲は送られません。指定の詳細は `specifications/interoperability/relays.md` を参照してください。
- **メディアアップロード:** 画像（JPEG/PNG/GIF/WebP）・動画（MP4/WebM）・音声（MP3）を 1 ファイル 25 MiB までアップロードできます。リバースプロキシを使う場合は `client_max_body_size` を 32m 程度に設定してください（Cloudflare 経由の場合はプランのボディサイズ上限にも注意）。
- **アップデートと更新履歴（v0.8.1〜）:** バージョンは 0.8.1、0.8.2 … とパッチ番号を進めます。リリースごとに `server/release/releases/<version>.json` を追加し、`server/release/release.go` の `CurrentVersion` を更新してビルドします。内容はアプリ内の「更新履歴」（`/updates`、各バージョン専用ページは `/updates/<version>`）と `GET /api/v1/updates` で公開されます。現在のバージョンは `/healthz` でも確認できます。
- **ファイアウォール:** 公開するのは前段の HTTPS（443）のみにし、`127.0.0.1:8787` を直接インターネットに晒さないでください。

## 8. トラブルシューティング

| 症状 | 確認すること |
| --- | --- |
| `/.well-known/knotia` の `instance` が `http://127.0.0.1:8787` になる | `.env` の `KNOTIA_INSTANCE_URL` が未設定。公開 HTTPS URL を設定して再起動 |
| Inbox が `401 invalid_signature` | 相手・自分の時計ずれ（5 分超）、`Host` ヘッダーを書き換えるプロキシ、`KNOTIA_INSTANCE_URL` の不一致 |
| Web UI が真っ白 / API エラー | `KNOTIA_WEB_DIR` のパス、または dev 時は Vite プロキシ先（`API_TARGET`）が正しいか |
| Docker で鍵が消える | `knotia-data` ボリュームが `/data` にマウントされているか、`KNOTIA_KNP_KEY_FILE=/data/knp-key.json` か |
