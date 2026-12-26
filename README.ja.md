<p align="center">
  <img src="web/static/logo.png" alt="KNOTIA logo" width="140" />
</p>

# KNOTIA

**Beyond Protocol Boundaries.**  
**One Platform. Every Protocol.**

KNOTIA は、独立した分散型ソーシャルプラットフォームです。独自のアカウント・ソーシャルグラフ・投稿・フェデレーションプロトコル（KNP）を持つ「ひとつの SNS」として動作しながら、ActivityPub（Mastodon / Misskey / Pleroma）、Nostr、AT Protocol（Bluesky）など異なるプロトコルとも相互接続します。

[English README](README.md)

> **ステータス:** v0.8.96 — **縦サブカテゴリーナビゲーションの統一**: 設定画面の左サイドバーに親ページの下へ子カテゴリーを縦に展開する形を戻し、選択した子カテゴリーの内容だけを表示するようにしました。管理画面にも同じ縦サブカテゴリーを採用し、デスクトップでは重複する横サブタブを非表示にして子カテゴリーごとのパネル切り替えに統一しています（モバイルの詳細画面では横タブを表示）。v0.8.95 — **設定・管理画面のページ構成整理**: 設定画面は左サイドバーを親ページのみに整理し、ページ上部の固定された横サブタブと、子カードを縦につなげた1ページ表示に刷新しました。管理画面は14タブを7ページ（概要／ユーザー・登録／インスタンス設定／お知らせ／モデレーション／配信・連合／拡張機能）に集約し、ページ内サブタブとつながったパネル表示に対応しました。権限による表示制御・件数バッジ・ディープリンクは維持しています。v0.8.94 — **メール通知のおやすみ時間（静音時間帯）**: 確認済みメールアドレスがあるアカウントは、設定 → 認証・API → メールアドレス から通知メールを送らない時間帯（`quiet_hours: {enabled, start, end, timezone_offset_minutes}`）を設定できます。おやすみ時間中のログイン通知以外の通知は保持され、時間帯の終了後に1通の「通知まとめ」メールとして送信されます。ログイン通知は常に即時、まとめ配信と併用する場合は両方の時間経過後に送信されます。v0.8.93 — **メール通知のまとめ配信とテスト送信**: 確認済みメールアドレスがあるアカウントは、設定 → 認証・API → メールアドレス から通知メールの配信頻度を「即時」「1時間ごと」「1日ごと」から選べます（`GET/PUT /api/v1/accounts/me/email/preferences` の `frequency`）。時間まとめ配信では通知をスナップショットにキューし、設定時間経過後に1通のメールへまとめて送信します。ログイン通知は常に即時です。`POST /api/v1/accounts/me/email/test` と「テストメールを送信」ボタンでSMTP 設定と到達性を確認できます。v0.8.92 — **メール通知の種類別設定**: 確認済みメールアドレスがあるアカウントは、11種類の通知イベント（フォロー・返信・メンション・いいね・リアクション・リポスト・DM・投票・予約投稿公開・フィードバック返信・ログイン通知）ごとにメール通知のオン／オフを `GET/PUT /api/v1/accounts/me/email/preferences` または 設定 → 認証・API → メールアドレス のチェックリストから設定できます。既定はフォロー・返信・メンション・DM・ログイン通知が有効で、いいね等はオフ。通知メール本文には投稿本文やDM内容を含めず汎用概要のみ記載します。 v0.8.91 — **管理画面インスタンス設定のカテゴリー整理**: 管理画面のインスタンス設定タブを、左のカテゴリー一覧（サーバー・データ／認証・セキュリティ／通知・連携／監視・運用、項目数・変更済み・未保存バッジ付き）と右の詳細に分かれた2ペイン構成に整理しました。検索は全カテゴリー横断、モバイルはカテゴリー一覧→詳細→戻る操作に対応します。設定値や API は変更ありません。 v0.8.90 — **ログイン試行の可視化とIP単位のブルートフォース対策**: ログイン成功・失敗（パスワード・2段階認証・パスキー）を IP・ユーザー名・理由・User-Agent 付きで記録し、同一 IP で失敗が上限に達すると一時的に `429 rate_limited` + `Retry-After` でログインを制限します（`login_ip_failure_limit` 既定30 / `login_ip_failure_window_minutes` 既定15、0で無効）。`audit` スコープの管理者は `GET /api/v1/admin/login-attempts` で試行履歴と制限中IPを確認し、`DELETE` で履歴・制限をクリアできます（管理画面の監査ログタブにも表示）。 v0.8.89 — **CAPTCHA対応（reCAPTCHA / Cloudflare Turnstile）**: 管理画面の「CAPTCHA・ボット対策」設定または `KNOTIA_CAPTCHA_*` 環境変数で、新規登録とログイン（パスワード・パスキー）に Google reCAPTCHA（v2 チェックボックス / v3 スコア＋action）または Cloudflare Turnstile を必須化できるようになりました。公開設定 `GET /api/v1/auth/captcha` でウィジェットを表示し、サーバー側で siteverify 検証。失敗時は captcha_required / captcha_failed / captcha_not_configured / captcha_unavailable を返します。 v0.8.88 — **メールによるパスワード再設定**: 確認済みメールアドレスを登録しているユーザーは、`POST /api/v1/auth/password-reset/email` でワンタイム再設定コード（kpr_…）をメールで受け取り、ログイン画面（または既存の `POST /api/v1/auth/password-reset`）からパスワードを再設定できるようになりました。未登録・未確認のアドレスにも同じ応答を返してアカウント列挙を防ぎ、IP とメールアドレスのレート制限、30分有効のコード、使用後の全セッション・APIトークン失効に対応しています。 v0.8.87 — **メールアドレス登録とログイン通知メール**: アカウントごとに非公開メールアドレスを登録し、6桁の確認コードで認証できるようになりました（`GET/PUT/DELETE /api/v1/accounts/me/email`、`POST /api/v1/accounts/me/email/verify`）。確認済みアドレスには、パスワード・2段階認証・パスキーでのログイン成功時にログイン通知メールを非同期送信します。管理画面の「メール・SMTP」設定グループまたは `KNOTIA_SMTP_*` 環境変数で SMTP（ホスト・ポート・STARTTLS/TLS/none・認証情報・From）を設定できます。 v0.8.86 — **アカウントの自己削除**: `DELETE /api/v1/accounts/me` に `{password, confirm}` を送るか、設定 → プロフィール → アカウントの削除から自分のアカウントを完全に削除（匿名化・無効化）できるようになりました。プロフィール・自己紹介・リンク・画像・ピン留めを消去し、全セッション・APIトークン・パスキー・TOTPを失効させます。既存投稿は「削除済みユーザー」名義で残ります。最後の管理者は削除不可（409 last_admin）、連続試行はレート制限、監査ログ `account.self_delete` に記録されます。 v0.8.85 — **プロフィールリンク**: プロフィールにラベル付きの外部リンクを最大5件掲載できるようになりました（`links: [{label, url}]`、ラベル1〜30文字、http/https の URL 500文字以内、重複URL拒否）。設定 → プロフィールから編集でき、本人・他ユーザーのプロフィールにチップ表示されます。アカウントのエクスポート／インポートにも含まれ、匿名化時は削除され、状態スナップショットに保存されます。 v0.8.84 — **スパム・乱用対策**: 投稿レート制限（`post_rate_limit_per_hour`、既定60/時、超過で 429 `rate_limited` + `Retry-After`）、重複投稿の検知（`duplicate_post_window_minutes`、既定10分、409 `duplicate_post`）、新規アカウントのリンク制限（`new_account_link_days`、既定0、403 `new_account_link_restricted`）を追加しました。いずれも管理画面の「スパム対策」グループから実行時に変更でき、環境変数でも初期値を設定可能です。管理者ロールは対象外です。 v0.8.83 — **会話（スレッド）ミュート**: 会話をミュートすると、その会話のルート投稿とすべての返信がタイムライン・検索・トレンド・フィード・リスト・プロフィール投稿・ブックマーク・通知から非表示になり、Web Push も送信されなくなります。`POST /api/v1/mutes` に `{kind:"thread", post_id}` を送ると会話をミュートでき、返信IDを指定してもルートに正規化されます（最大200会話）。`GET /api/v1/mutes` はプレビュー付きの `threads` を返し、postView には `thread_root_id` / `viewer_thread_muted` / `viewer_thread_mute_id` を追加しました。投稿アクションバーに会話ミュートボタン、設定 → 安全 → 会話ミュートに一覧と解除を追加しています。 v0.8.82 — **ブックマークのフォルダ整理**: ブックマークを名前付きフォルダ（最大50文字、ブックマークがなくなると自動的に消える暗黙フォルダ）に整理できるようになりました。`POST /api/v1/posts/{id}/bookmark` に任意の `{folder}`、`PATCH /api/v1/bookmarks/{postId}` でフォルダ移動（空文字で未分類）、`GET /api/v1/bookmarks` に `folder=名前`／`folder=`（未分類）フィルタと `folders` 件数・`unfiled_count`・`total`、一覧の投稿に `bookmark_folder` を追加しました。ブックマーク画面にフォルダチップと投稿ごとのフォルダ選択（新規フォルダ作成対応）を追加しています。 v0.8.81 — **セキュリティイベントの Webhook 連携**: 既存の Webhook に `session.created` / `session.revoked` / `token.created` / `token.updated` / `token.rotated` / `token.revoked` / `two_factor.enabled` / `two_factor.disabled` / `two_factor.recovery_regenerated` / `two_factor.reset` を追加しました。既存の HMAC 署名付き配信で届き、プレーンテキストのトークン・パスワード・リカバリーコードは含みません（メタデータのみ）。イベント購読上限を 20 件に引き上げ、管理画面の Webhook タブに日本語ラベルを追加しました。`*` 購読の Webhook は新しいセキュリティイベントも受信します。 v0.8.80 — **パスキーを第2要素として認める設定と API トークン編集**: 新設定 `two_factor_accept_passkey`（`KNOTIA_TWO_FACTOR_ACCEPT_PASSKEY`、既定 false）で、パスキー登録済みのアカウントを 2段階認証（TOTP）必須ポリシーの対象外にできるようにしました（管理画面「認証・投稿」）。API トークンは `PATCH /api/v1/auth/tokens/{id}` で名前・スコープ・`allowed_ips`・有効期限（`expires_in_days: 0` で無期限）を作成後に編集でき、プレーンテキスト・ID・プレフィックスは変わらず、省略項目は維持されます。トークン一覧に「編集」インラインフォームを追加しました。 v0.8.79 — **セッション異常検知と信頼済みデバイス**: アカウントごとにログイン元の IP と User-Agent の組み合わせを既知クライアントとして記録し（最大50件・スナップショット永続化）、初めての端末からのログインをセッションの `new_device` とログイン通知（「新しい端末からのログインがありました」）で知らせるようにしました。`POST|DELETE /api/v1/auth/sessions/{id}/trust` で端末を信頼済み／解除でき、同じ端末のセッションと今後のログインに引き継がれます。セッション・端末カードに「信頼済み」「新しい端末」バッジと信頼操作、通知一覧に「新しい端末」タグを追加しました。 v0.8.78 — **API トークンの IP 許可リスト**: API トークン作成時に任意の `allowed_ips`（IPv4 / IPv6 の単一 IP または CIDR、最大20件、正規化・重複除去）を指定できるようになりました。許可外の IP からのリクエストは `403 token_ip_not_allowed` で拒否され、空欄・未指定は無制限です。トークン再発行でも許可リストが引き継がれ、作成フォームに「許可 IP / CIDR」入力を追加し、トークン一覧に「IP制限」を表示します。 v0.8.77 — **アカウントセキュリティのセルフサービス**: パスワード・2段階認証・パスキーでのログイン成功時に、ログイン方法と接続元 IP を含む `login_alert` 通知をアカウントへ作成するようにしました。通知一覧に「セキュリティ」フィルターと「セッションを確認」ボタンを追加し、Web Push の通知設定に「ログイン通知」を追加しました。設定 → 認証・API → 2段階認証（TOTP）からリカバリーコードを再発行でき（`POST /api/v1/auth/2fa/totp/recovery-codes`、以前のコードは無効化）、API トークンも `POST /api/v1/auth/tokens/{id}/rotate` と「再発行」ボタンで同じ権限・有効期限のまま再発行できます（旧トークンは即時失効）。 v0.8.76 — **2段階認証の強化**: TOTP セットアップの応答にサーバー生成の SVG QR コード（`qr_svg`）を追加し、設定画面と登録ゲートに表示するようにしました。`two_factor_policy`（`off` / `admins` / `all`、`KNOTIA_TWO_FACTOR_POLICY`）で対象アカウントに TOTP 登録を必須化でき、登録が完了するまで `/auth/me`・`/auth/2fa`・TOTP セットアップ/確認・ログアウト以外の認証済み API は `403 two_factor_enrollment_required` を返し、Web UI は QR コード付きの登録ゲートを表示します。管理画面のユーザー詳細で 2FA 状態を確認でき、`POST /api/v1/admin/users/{id}/2fa/reset`（`users.reset`）で TOTP シークレットとリカバリーコードをリセットできます（`user.reset_2fa` 監査ログ）。 v0.8.75 — **セッション管理とスコープ付き API トークン**: ログイン中のセッションに User-Agent・IP・最終利用・期限を記録し、設定 → セキュリティ → 「セッション・端末」から一覧表示・個別失効・一括失効ができます。API トークンには `read` / `write` / `admin` の権限と有効期限（`expires_in_days`）を設定でき、パスとメソッドに応じて認証時に強制します。API トークンからはトークン・パスキー・2段階認証・セッションを管理できません（`403 session_required`）。scopes を省略した既存トークンは従来どおりフルアクセスです。 v0.8.74 — **TOTP 2段階認証**: 認証アプリによる2段階認証を追加しました（標準ライブラリ実装の RFC 6238 TOTP、±1ステップのスキュー許容、同一ステップの再利用防止）。セットアップ確認後にリカバリーコード8個を一度だけ発行し、サーバーにはハッシュのみ保存します。TOTP 有効アカウントのパスワードログインは5分間有効なチャレンジを返し、`POST /api/v1/auth/login/2fa` で認証コードまたはリカバリーコードを検証してセッションを発行します。設定 → セキュリティ → 「2段階認証（TOTP）」からセットアップ・状態確認・無効化ができます。 v0.8.73 — **カスタム絵文字のフェデレーション配布**: ActivityPub の投稿（Create/Update）に Emoji タグ（shortcode と絶対画像 URL）を付与し、EmojiReact/Undo にもタグを付けます。受信した Note の Emoji タグは投稿の `emoji_urls` に保存（画像は `/ap/media` プロキシ経由）。KNP は投稿に `emoji_urls`、EmojiReact/Undo に `emoji_url` を追加し、受信側は投稿・引用でリモート絵文字をインライン描画します。 v0.8.72 — **カスタム絵文字リアクションとピッカー検索**: カタログのカスタム絵文字でリアクションでき（`:shortcode:` を正規化して `emoji_url` を保存、未知／無効トークンは 400）、リアクションピルに画像表示、リアクションピッカーから選択可能です。コンポーザーの「カスタム」タブに検索とカテゴリチップを追加し、Nostr へのカスタム絵文字リアクションは NIP-30 emoji タグ付きで送信します。 v0.8.71 — **カスタム絵文字カタログ**: インスタンス共通のカスタム絵文字（shortcode・画像 URL またはアップロード・カテゴリ・有効／無効）を管理コンソールの「カスタム絵文字」タブと `/api/v1/admin/emojis` API で管理できます。`GET /api/v1/emojis` で有効な絵文字を公開し、投稿・引用・プレビューで `:shortcode:` がインライン画像として描画されます。絵文字ピッカーはサーバーカタログとブラウザー内ローカル絵文字を統合表示します。 v0.8.70 — **アウトバウンド Webhook**: 管理画面から最大50件の送信先を登録し、投稿・アカウント登録・通報・フィードバックなどのイベントを HMAC-SHA256 署名付き HTTP POST で通知できます。テスト送信、シークレット再生成、配信ログ（最大200件・絞り込み）、失敗配信の再送に対応し、管理コンソールに「Webhook」タブと `/api/v1/admin/webhooks` API を追加しました（settings.read/write スコープ）。 v0.8.69 — **監視・メトリクス**: `GET /metrics` が Prometheus 形式のメトリクス（ビルド情報、稼働時間、goroutine、SSE 接続数、メモリ／GC、アカウント・投稿・メディア・孤立メディア・配信・モデレーション件数、プラグイン健全性・リクエスト数）を公開します。`metrics_token` 設定時は Bearer／`X-Metrics-Token` 認証が必要です。設定の「監視・メトリクス」で `metrics_enabled`（無効時は 404）とトークンを管理できます。`GET /api/v1/admin/system` と運用状況の「システム状態」カードで実行時情報・ストア統計・プラグイン状態を確認でき、30秒ごとに自動更新されます。 v0.8.68 — **高度な検索・発見**: `GET /api/v1/search` が `from:` / `has:`（media/image/video/audio/poll/quote/cw）/ `is:`（reply/original/quote）/ `since:`・`until:` / `protocol:` / `sort:` / `-除外語` / `"フレーズ"` の演算子と対応するクエリパラメータに対応しました。`post_total` と解析結果を返し、新しい順／古い順の並び替えができます。検索画面には絞り込みパネル（投稿者・種類・投稿タイプ・プロトコル・期間・並び順）、結果タブ（すべて／投稿／アカウント／タグ）、タグチップ、条件を演算子として保存する検索保存を追加しました。v0.8.67 — **UI アニメーションとオン／オフ切替**: 画面切り替え・投稿カード・通知一覧・設定／管理カード（軽い時間差付き）・概要の統計カード・モーダル・ウィンドウ・ライトボックス・モバイルドロワー・バナー・パネル・ボタン／チップ／ナビのホバーと押下・アバター・フォーム部品などに、140〜340ms の控えめなアニメーションとトランジションを追加しました。設定 → 表示設定 → テーマ・外観の「アニメーション効果」でオン／オフを切り替えられ（localStorage `knotia-motion`・`<html>` の `data-motion`）、OS の `prefers-reduced-motion` も未指定時に自動で尊重します。v0.8.66 — **コンテンツ警告（CW）・スポイラー折りたたみ**: 投稿・返信・下書き・予約投稿に content_warning（最大300文字、前後空白除去）を付けられるようになりました。composer と返信フォームに CW 入力を追加し、タイムラインと引用投稿では CW 付きの本文・メディア・引用・投票を折りたたんで「内容を表示／内容を隠す」で開閉できます。編集・編集履歴でも CW を記録し、ActivityPub は Note の summary と相互変換、KNP は投稿 JSON で保持、Nostr の個人署名では NIP-36 の content-warning タグを付与します。v0.8.65 — **Web Push 通知**: アプリを閉じていてもブラウザー／PWA に通知を届ける Web Push に対応しました。VAPID 認証と aes128gcm 暗号化を Go 標準ライブラリのみで実装し、設定 → 通知・Web Push から端末の登録／解除、テスト通知、イベント別の通知オン／オフ（フォロー／返信／メンション／いいね／リアクション／リポスト／DM／投票／予約投稿／フィードバック返信）、登録デバイスの管理ができます。通知クリックでアプリの通知一覧（/?view=notifications）が開きます。管理設定: web_push_enabled / web_push_vapid_subject。v0.8.64 — **メディアライブラリ・整理 UX**: 管理コンソールにメディアライブラリ（`GET /api/v1/admin/media`）を追加し、孤立／使用中・種類・キーワード（ファイル名/ID/所有者）での絞り込み、並び替え、ページ送り、サムネイル、所有者・使用状況の表示に対応しました。メディア集計に種類別の件数・容量内訳（`types`）を追加し、孤立メディアを個別に選択してまとめて削除（`POST /api/v1/admin/media/cleanup` の `ids`、最大500件、使用中・不存在はスキップ、再認証必須・`media.cleanup_selected` 監査）できるようにしました。v0.8.63 — **プラグインのヘルス診断**: 外部アダプタプラグインにヘルスサマリー（登録数・正常／劣化／一時停止・リクエスト／成功／失敗）、最終レイテンシ、最終失敗日時、直近5件のエラー履歴を追加しました。`POST /api/v1/admin/plugins/test-all` で設定済みの全プラグインを一括疎通テストでき、管理画面にもサマリータイル・エラー履歴・「すべて疎通テスト」ボタンを追加しています。v0.8.62 — **管理者ロールとスコープ付き権限**: 管理者権限をフル管理者（admin）・モデレーター（通報対応・投稿削除・フィードバック・ユーザー停止・認証情報失効・監査ログ）・オペレーター（設定・連合/リレー・プラグイン・配信・登録・お知らせ・ユーザー閲覧・監査ログ）の3ロールに分割しました。管理 API は17種類のスコープでサーバー側検証され、権限不足は 403 insufficient_scope を返します。スコープ付き管理者はフル管理者アカウントを変更できず、管理画面のタブ・統計カード・操作ボタンも権限に応じて表示されます。アカウント応答に admin_scopes を追加しました。v0.8.61 — **管理セキュリティ・監査・プラグイン運用**: お知らせに下書きと予約公開（`publish_at`）を追加し、監査ログに語句検索・操作/実行者/期間の絞り込み・CSV エクスポートを追加しました。外部アダプタプラグインには管理画面から実行できる疎通テスト（`POST /api/v1/admin/plugins/{protocol}/test`）を追加。バックアップ復元・アカウント匿名化・KNP 鍵ローテーション・メンテナンス切替・設定の全リセット・孤立メディア削除には、管理者パスワードによる再認証（`POST /api/v1/admin/reauth`、15分有効な `X-Admin-Reauth` トークン、`admin_reauth_required` で切替可能）を必須化しました。v0.8.60 — **インスタンス設定・バックアップ運用**: 管理画面のインスタンス設定に検索・折りたたみ・「既定値から変更」バッジ・項目ごとのリセット・保存前の差分プレビュー・秘密情報を除外したエクスポート/インポートを追加。一般ユーザーの書き込みを停止するメンテナンスモード（閲覧・ログインは可・バナー表示）、JSON スナップショットのバックアップ／確認付き復元、メディア使用量の集計と期間指定の孤立メディア削除に対応しました。v0.8.59 — **配信・連合運用の強化**: 管理コンソールの配信ログに詳細パネル、単体再送・デッドレター一括再送（再送用データが保存された KNP 配信）、サマリーカード、ドメイン別の配信状況集計と検索・絞り込みを追加しました。連合ポリシーは検索・理由・日時付きのブロック/許可リスト管理、テキスト一括追加、JSON エクスポート/インポート、配信詳細からの「このドメインをブロック」に対応しました。v0.8.58 — **ユーザー管理の強化**: 管理コンソールのユーザー一覧に検索・ロール/状態絞り込み・並び替えを追加し、詳細パネルでセッション・APIトークン・パスキー・メディア使用量・連携 Identity・監査履歴・管理者メモを確認できます。理由・期限付きの停止（期限経過で自動解除）、セッション/トークン/パスキーの失効、30分有効のワンタイムパスワード再設定コードの発行（ログイン画面から再設定）、ユーザー名入力確認付きの匿名化に対応しました。v0.8.57 — **管理ダッシュボードの運用アラート・クイック解決・自動更新**: 管理コンソールの概要に対応が必要な項目（デッドレター・失敗した配信・再試行待ち・承認待ち登録・未対応通報・未対応フィードバック）を件数付きアラートで表示し、ワンタップで絞り込み済みの該当画面へ移動できます。数字カードもクリックで各管理画面へ遷移し、概要を開いている間は30秒ごとに自動更新します。`/api/v1/admin/overview` に `reports_open` を追加しました。v0.8.56 — **管理者画面もモバイルで一覧→詳細の2段階に**: モバイル幅で管理コンソールを開くと、管理コンソールのヘッダーカード付きのカテゴリ別一覧（インスタンス / モデレーション）を表示し、項目を選ぶとその管理ページへ遷移します。詳細ヘッダーには戻るボタンと項目名を表示し、戻る操作や Escape で一覧に戻れます。デスクトップの管理画面は従来どおりです。v0.8.55 — **モバイル設定を一覧→詳細の2段階に**: モバイル幅で設定を開くと、プロフィールヘッダー付きのカテゴリ別設定一覧を表示し、項目を選ぶとその設定ページへ遷移します。詳細ヘッダーには戻るボタンと項目名を表示し、戻る操作や Escape で一覧に戻れます。デスクトップの設定画面は従来どおりです。v0.8.54 — **「アプリを追加」を設定へ移動・更新履歴をサイドバー既定から外す**: メインサイドバーの投稿ボタン付近に一時表示されていた「アプリを追加」ボタンを設定ウィンドウ左メニューの最下部へ移動しました。更新履歴は左サイドバーの既定項目から外し、設定 → 表示設定 → ナビゲーションから再追加できます（既存設定は一度だけ移行）。v0.8.53 — **チャット連携の未読バッジ・通知・再送**: Linoa / Fluxer / Zulip で最近開いたチャンネル（各サービス最大3件）をページを開いている間に定期確認し、サービスレール・チャンネル一覧・メッセージのナビバッジに未読数を表示。新着はアプリ内通知とデスクトップ通知（任意）で知らせ、送信失敗時は内容を保持して「再送」できます。v0.8.52 — **AT Protocol の画像・引用投稿**: Bluesky / PDS への投稿で画像を最大4枚（ALTテキスト・aspectRatio付き、各2MBまで）アップロードし（`uploadBlob` + `app.bsky.embed.images`）、AT Protocol 投稿の引用（`embed.record`）と画像との併用（`recordWithMedia`）に対応しました。テキストは 300 graphemes / 3000 bytes 上限、動画・音声・投票は未対応です。v0.8.51 — **AT Protocol のログインを再起動後も維持**: OAuth のアクセストークン・リフレッシュトークン・DPoP 鍵をサーバー側の状態データ（JSON / PostgreSQL）に保存し、起動時に自動復元、期限切れ時は自動リフレッシュ、ログアウト時は保存データも削除するようにしました。管理設定 `atproto_persist_sessions`（`KNOTIA_ATPROTO_PERSIST_SESSIONS`、既定オン）でオン／オフできます。アプリパスワードのセッションは従来どおりメモリ内のみです。v0.8.50 — **Bluesky / AT Protocol のログインを簡単に（OAuth 対応）**: 設定 → 連携・Identity → AT Protocol の「Bluesky でログイン」から AT Protocol OAuth（DPoP + PKCE + PAR）でログインできるようにしました。アプリパスワードログインも1ステップ化し、ログイン時に Identity リンクと PDS セッション作成が自動で完了します。ログアウトボタンも追加。v0.8.49 — **メッセージサービスの切り替え**: 設定 → 表示設定 → ナビゲーション → チャットサービス から、メッセージ画面の左レールに表示する KNOTIA DM / Linoa / Fluxer / Zulip をオン／オフできるようにしました。設定はブラウザーごとに `knotia-nav-config-v1` へ保存されます。v0.8.48 — **Fluxer・Zulip 連携**: Fluxer は Bot トークンまたはユーザーセッショントークン、Zulip はメールアドレスと API キーで接続し、サーバー／チャンネル／トピック／招待／メッセージを KNOTIA のメッセージ画面から管理できるようにしました。v0.8.47 — **サイドバー表示形式と公式ロゴ**: 設定 → 表示設定 → ナビゲーションでサイドバーを「文字付／アイコンのみ／文字のみ」から選択できるようにしました。Concrnt と Matrix のサイドバーアイコンを各公式サイトのロゴに差し替えました。v0.8.46 — **メッセージ3ペイン化と Linoa 連携**: メッセージ画面をサービスレール／会話・コミュニティ一覧／チャット画面の3ペイン構成に刷新し、Linoa に OAuth 2.0 PKCE でログインして KNOTIA からコミュニティ・チャンネル・招待・メッセージを管理できるようにしました。Fluxer・Zulip は同じプロバイダー登録制で将来対応予定です。v0.8.45 — **新規登録ポリシー**: 管理者が「オープン状態／承認制／招待制／新規登録お断り」の4つから選択でき、承認待ち登録の承認・拒否、招待コードの発行・コピー・失効を管理画面の「登録・招待」タブから行えます。登録画面もポリシーに応じて切り替わります。v0.8.44 — **サイドバー・モバイルナビゲーションのカスタマイズと設定集約**: 設定 → 表示設定 → ナビゲーションから、サイドバーとモバイル下部バーの項目を並び替え・追加・非表示にできます（最大4件、ドロワー重複省略トグル、初期設定に戻す対応）。フィードバックとライト/ダークテーマ切替は設定画面（サポート / 表示設定）へ移動しました。v0.8.43 — **ライトボックス拡大・絵文字履歴/カスタム絵文字・MFMプレビュー・Concrnt選択UI・タイムライン操作改善**: ズーム/スワイプ対応のメディアビューア、最近の絵文字とカスタム絵文字、MFMサブセットプレビュー、Concrntコミュニティのドロップダウン選択、自動無限スクロール・引っ張って更新・読了位置記憶、ALT編集UIを追加しました。v0.8.42 — **Matrix ライブ同期**: Matrix ページで /sync によるリアルタイム同期、ルーム未読バッジ、既読レシート、自動再接続を実装しました（E2EE 復号は未対応）。v0.8.41 — **通知センター・ハッシュタグ・プロフィール・マイ連携・PWA共有**: 通知のグループ化と種類別タブ、ハッシュタグページ、ヘッダー画像・ピン留め・共有QR、マイ連携ダッシュボード、自動テーマ・コンパクト表示、Web Share Target、コンポーザーの自動保存・プレビュー、オンボーディングを追加しました。v0.8.40 — **メディアビューア・コンポーザー強化・外観設定・新着ピル**: 全画面メディアライトボックスとプロフィールのメディアタブ、コンポーザーのドラッグ＆ドロップ／貼り付け／絵文字ピッカー／投稿先別文字数表示、テーマ・アクセントカラー・文字サイズ設定、タイムラインの「新着 N 件」ピルと「もっと読み込む」を追加しました。v0.8.39 — **プラグインサンドボックスとヘルス監視**: 外部アダプタプラグインにプライベートネットワーク接続拒否（既定）、ケイパビリティ許可リスト、毎分リクエスト上限、連続失敗時のサーキットブレーカーを追加し、管理画面で状態確認・リセットができるようにしました。v0.8.38 — **クロスポスト管理ハブとリモート引き継ぎ**: ネイティブ投稿なしの単独クロスポストも登録・一覧・削除できる「クロスポスト」画面を追加し、旧 KNOTIA インスタンスの URL と API トークンだけでプロフィール・投稿・メディア・DM・フィード等を現在のアカウントへ取り込む「リモート引き継ぎ」を実装しました。v0.8.37 — **選択中表示とホバーエフェクトの調整**: いいね済み・ブックマーク・リポスト等の選択中アクションは通常時はアイコンのみアクセント色（☆は塗りつぶし）にし、丸背景エフェクトはマウスホバー／フォーカス／押下時のみ表示するよう調整しました。v0.8.36 — **投稿アクションのエフェクト統一とリポストのトグル対応**: いいね済みの☆に丸背景エフェクトを復活させ、返信・引用・リポスト・ブックマーク・リアクション・編集など全投稿アクションのホバー／押下／選択中エフェクトをアクセント色に統一しました。リポストも再クリックで取り消せます。v0.8.35 — **操作通知の整理とアクションバーの安定化**: いいね等の操作ごとに出ていた通知バナーを廃止し、投稿アクションバーを固定幅の等間隔セルにして件数の増減でアイコンが動かないようにしました。いいね済みは☆が紫になるだけのシンプルな表示に変更しました。v0.8.34 — **いいね・リアクションのプラットフォーム別表示と UI 整理**: いいねボタンは KNOTIA のいいね数を既定表示し、ホバー／タップでプラットフォーム別のいいね数を表示します。Misskey・Akkoma（ActivityPub）、Concrnt、Nostr の絵文字リアクションを取り込み、カスタム絵文字画像にも対応。いいねは再クリックで取り消し可能（ActivityPub/KNP は Undo、Nostr は NIP-09 kind 5 をブラウザー署名）になりました。ホームのタイムライン表示フィルターは設定へ移動、トレンドは上位5件、投稿結果は失敗時のみ表示、投稿画面はホームからモーダルへ移しました。v0.8.33 — **カスタムプロトコル（外部アダプタプラグイン）の管理画面対応**: 管理コンソールの「プラグイン」タブまたは `GET/PUT /api/v1/admin/plugins` から、外部 HTTP アダプタプラグインを追加・編集・削除できるようにしました。検証後に `var/adapter-plugins.json` へ原子的に保存し、実行中のアダプターを再起動なしで即時入れ替えます（トークンはマスク表示・空欄なら維持・明示削除可）。ネイティブ投稿の削除は `delete` 対応のプラグインプロトコルにも伝播します。v0.8.32 — **PWA 対応とスマホ UI 刷新**: インストール可能な PWA（manifest・マスク可能アイコン・アプリシェルをキャッシュしてオフライン時は SPA にフォールバックする Service Worker・「アプリを追加」ボタン）と、スマホ向けナビゲーションの全面的な見直し（下部バーをホーム／通知／メッセージ／検索／メニューの5項目に整理、全画面へ移動できるスライド式メニュードロワー、投稿 FAB、タップ領域拡大、safe-area 対応、設定/管理画面の横スクロールタブ化）を実施しました。v0.8.31 — **設定画面のサブナビゲーション整理**: 設定ウィンドウのサイドバーを Discord / Stella 風の親項目＋インデントされたサブ項目に拡張しました。項目の多い「連携・Identity」（リンク済み Identity / Nostr / AT Protocol / Concrnt / Matrix）、「認証・API」「ミュート・ブロック」「プロトコル・配信」「データ・移行」でサブ項目を展開し、サブページごとに内容を切り替えます。モバイルでは上部のサブタブを使用し、Concrnt/Matrix からの設定リンクは該当サブ項目を直接開きます。v0.8.30 — **公開 API と SDK v0.2**: `GET /api/v1/meta`（バージョン・対応プロトコル・ドキュメントリンク等）、自己完結 HTML の API リファレンス `/api/docs`、OpenAPI 3.1 `/api/openapi.json` を追加し、TypeScript SDK `@knotia/sdk` を v0.2 に更新しました。Bearer API トークン認証、FormData メディアアップロード、投稿先 targets・削除結果・クロスポスト登録、DM・下書き・リスト・フィード・各プロトコル連携 API を SDK から利用できます。v0.8.29 — **他サービスへの投稿削除連携**: KNOTIA でネイティブ投稿を削除すると、AT Protocol（PDS の `deleteRecord`）、Nostr（NIP-09 kind 5。ブリッジ投稿はサーバー鍵、個人鍵投稿はブラウザー署名）、Concrnt（クライアント署名の `delete.json` ドキュメント＋ローカル取り込みコピーの削除）、Matrix（ブラウザーのアクセストークンで redaction）へ削除を伝播します。投稿時のクロスポスト ID を自動登録し、削除結果にサービスごとの成功／失敗を表示します。v0.8.28 — **独自ドメイン AT Protocol ハンドル対応の案内**: `alice.example.com` のような独自ドメインハンドルは AT Protocol 標準の解決（`_atproto` DNS TXT / `/.well-known/atproto-did`、公開 AppView の resolveHandle）で DID に解決でき、ユーザーごとの Identity リンク＋PDS セッションの流れでそのまま利用できることを確認・案内追加しました。解決できない場合は `did:plc:…` / `did:web:…` を直接入力できます。設定画面のプレースホルダーと仕様書を更新しました。v0.8.27 — **AT Protocol をユーザーごとの設定に変更**: サーバー側の共有 AT Protocol ブリッジ（`atproto_bridge_*` 管理設定・環境変数・自動投稿フォールバック）を廃止しました。AT Protocol は各ユーザーが設定 → 連携・Identity で自身の Identity をリンクし、PDS セッションを作成して投稿します（セッションはユーザーごとにサーバーメモリ内のみ・再起動で消えます）。`GET /api/v1/atproto/session` で接続状態を確認でき、Identity と PDS セッションの両方が有効なときだけ投稿先「AT Protocol」が選択可能です。テキストのみ・300 graphemes / 3000 bytes の上限は維持します。v0.8.26 — **アカウントアーカイブ v2（メディア・ローカル DM のエクスポート／インポート）**: アカウントのエクスポート／インポートに、アップロード済みメディアのファイルデータ（JSON 内 base64）とローカル DM（会話・メッセージ・添付）を追加しました。インポート時はメディアを決定的な新 ID で復元し、投稿・DM の `/media/{id}` 添付 URL を自動で付け替えます。DM は参加者をローカルアカウントへ解決し、既存の 1:1 会話への統合・グループ照合・メッセージ重複排除を行います。v1 アーカイブも引き続きインポート可能、上限 96 MiB。DM・メディアを含むためアーカイブは平文 JSON であり、安全に保管してください。v0.8.25 — **アカウント移行の仕上げ**: 同一インスタンス内の KNOTIA アカウントへの Move で、アップロード済みメディアの所有権とローカル DM（1:1・グループ会話、メッセージ、送信者スナップショット、既読状態。移行先に同じ相手との 1:1 会話がある場合は時系列順で統合）を移行先へ引き継ぐようにしました。リモート ActivityPub への Move は、変更前に移行先 Actor の `alsoKnownAs` に旧 Actor URL が含まれるか検証し、未設定なら具体的な対処方法付きで拒否します（旧 Actor URL は設定画面に表示）。v0.8.24 — **Concrnt サブキー保存の修正**: 設定画面で有効な Concrnt キーを入力すると保存前に「設定済み」表示へ切り替わり localStorage に保存されず再読み込みで消える問題を修正しました。保存状態と入力を分離し、明示的な保存ボタン・未保存警告・入力欄からフォーカスを外した際の自動保存を追加しています。v0.8.23 — **AT Protocol の PDS 一般対応**: AT Protocol 投稿は Bluesky 専用 API ではなく、アカウントの DID ドキュメントから解決した PDS に標準レコード（`app.bsky.feed.post`）を書き込む方式であることを明確化し、Bluesky・Blacksky・自前 PDS のいずれでも動作するよう表示・文言・仕様を一般化しました。任意の `atproto_bridge_pds` 上書き設定と `GET /api/v1/bridges` の `pds` 表示を追加（Blacksky の AppView 専用 `community.blacksky.feed.*` 投稿は別レキシコン・AppView 保存のため未対応）。v0.8.22 — **Nostr / AT Protocol の設定なし自動投稿ブリッジと Concrnt 即時取り込み**を追加しました。Nostr はインスタンスが自動生成・保存するブリッジ鍵（`var/nostr-bridge-key.json`）でユーザー設定なしに kind 1 ノートを投稿でき（32 KiB 上限、`via KNOTIA` 表記、個人鍵があれば個人署名を優先）、AT Protocol は管理者が1回設定する共有 Bluesky ブリッジアカウント（`atproto_bridge_identifier` / `atproto_bridge_app_password`）でユーザー設定なしに公開テキスト投稿が可能です（300 graphemes / 3000 bytes 制限を守り、超過分は grapheme 境界で省略して `via KNOTIA` 表記を付与。メディア・投票・引用は明確に拒否、個人のリンク済み PDS セッションを優先）。`GET /api/v1/bridges` でブリッジ状態を確認できます。Concrnt へ投稿した内容はコミット成功直後に KNOTIA のタイムライン／コミュニティ表示へ即時取り込まれます（定期同期とは重複排除）。v0.8.21 — **投稿先の複数選択と Concrnt サブキー修正**を追加しました。ホーム投稿欄のプロトコルチップは実際の「投稿先（複数選択可）」になり（すべて／KNOTIA／ActivityPub／Nostr／AT Protocol／Concrnt／Matrix）、投稿先ごとの成功・失敗結果を表示します。Concrnt だけを選んだ場合はネイティブ投稿や ActivityPub 配信を行わず、`POST /api/v1/posts` の `targets` で KNP／ActivityPub／連携 Identity の配信を制御します。タイムライン表示フィルターは投稿欄から分離してタイムライン上部に移動しました。Concrnt のサブキー文字列（`concrnt-subkey …`、旧 `concurrent-subkey`）はトークン内のアカウント CCID を作者に使い、CKID をサブキー公開鍵から算出するよう修正し、設定画面で署名セルフテストと CKID／ドメインを確認できます。Matrix ページで選んだルームをホーム投稿先に設定する機能も追加しました。v0.8.20 — **Matrix クライアント機能**を追加しました。設定 → 連携・Identity で Matrix ホームサーバーとアクセストークンをこのブラウザー（localStorage のみ、KNOTIA サーバーには送信しない）に保存し、Matrix ページから公開ルーム／参加済みルームの閲覧、ルーム参加・退出、テキスト・返信・メディア送信、認証付きメディア表示を行えます（ブラウザーから Matrix ホームサーバーへ CORS で直接接続）。サーバー側には公開ルーム／ルームメッセージ読み取り API も追加し、未接続でも公開ルームのプレビューが可能です。E2EE の復号とフル同期は未対応です。v0.8.19 — **Matrix プロトコル接続（読み取り専用）**を追加しました。管理画面のリレーから Matrix ホームサーバーを登録し、公開ルームディレクトリ・プロフィール・ルームメッセージ（`m.text` / `m.notice` / `m.emote` / メディア / 返信 / メンション）を読み取って `mxc://` のメディア URL を変換、world_readable / guest_can_join の公開ルームをタイムラインへ定期取り込み（起動直後 + 90秒ごと、重複排除、最新 500 件キャッシュ）できます。メッセージ取得には Matrix アクセストークンまたはゲスト登録を使用します。Matrix への書き込み・ルーム参加・E2EE 復号・フル同期は未対応です。v0.8.18 — **アカウント移行（Move）**を追加しました。パスワード確認付きで別の KNOTIA（同一インスタンス / リモート）または ActivityPub アカウントへ移行でき、ローカルフォロワーの付け替え・重複フォロー集約・KNP / ActivityPub の Move 配信・旧アカウントの `moved_to` 表示と投稿禁止（403 account_moved）・移行先 Actor の alsoKnownAs / 旧 Actor の movedTo に対応しています。v0.8.17 では Concrnt の実際のキー形式に対応しました。`concrnt-subkey …` のサブキー文字列（CIP-13、`concrnt-ecrecover-subkey` 署名）、12語 BIP39 リカバリーフレーズ（英語・日本語）、旧形式 64 hex マスターキー（`concrnt-ecrecover-direct` 署名）を受け付けます。v0.8.16 では Concrnt の秘密鍵設定を**設定 → 連携・Identity → Concrnt**に統一しました。投稿先コミュニティは設定から Concrnt ページへ移動して選択し、ホームの通常投稿欄からそのコミュニティへ公開投稿をクロスポストできます。v0.8.15 では **Concrnt コミュニティ**に本格対応しました。Arrival Lounge などの古参コミュニティも含めて発見し、投稿にコミュニティ情報（名前・説明・バナー）を付与、Concrnt ビューでコミュニティ一覧・詳細・タイムラインを閲覧でき、ブラウザ保持の secp256k1 鍵で署名してコミュニティへ投稿（`POST /api/v1/concrnt/commit`）できます。v0.8.14 では **Concrnt**（https://square.concrnt.net/protocol/）を新しい接続先プロトコルとして追加しました。管理画面から Concrnt サーバーを登録でき、サーバー検出・エンティティ解決・プロフィール／投稿の読み取り（plaintext / markdown / gfm / mfm / media / reply / reroute）、公開コミュニティタイムラインの定期取り込み（既定: `https://ariake.concrnt.net`、読み取り専用）に対応しています。v0.8.13 では長文投稿の折りたたみ（**続きを読む / 折りたたむ**、特に Nostr）と**管理画面から変更できるインスタンス設定**を追加しました。環境変数で設定していた項目を管理コンソールの「インスタンス設定」タブからほぼすべて変更でき、`var/settings.json` に保存されます（リアルタイム反映／要再起動の表示、監査ログ対応）。v0.8.12 ではメディア・連合運用の大幅アップデート: **S3 互換メディアストレージ**（`KNOTIA_S3_*`）、**画像サイズ取得**（JPEG/PNG/GIF/WebP）、所有者向け**メディアライブラリ**タブ、**ActivityPub リレー購読の Accept 追跡・永続化・24時間ごとの更新**、任意の**投稿編集期限**（`KNOTIA_EDIT_WINDOW`）を追加しました。v0.8.11 では**Nostr** が Identity リンクなしでも設定済みリレーから最近の公開 kind 1 ノートを定期取り込みし（起動直後＋60秒ごと、明らかなスパムは除外）、**AT Protocol** が **Jetstream**（公開エンドポイントまたは管理画面で追加した `ws://` / `wss://` リレー）から公開投稿をリアルタイム受信するようになりました。facets・返信・引用・プロフィールキャッシュと最新 500 件のリモートキャッシュ上限に対応しています。v0.8.10 では ActivityPub リレーを Mastodon / Misskey 形式の **Inbox URL**（例: `https://relay.fedibird.com/inbox`）で保存・配送するように統一しました。Pleroma / Akkoma 形式の Actor URL を登録した場合も、リレー Actor ドキュメントが示す Inbox URL に自動変換します。v0.8.9 では ActivityPub リレー連合の修正として、管理者 Actor からの Follow 購読ハンドシェイク（無効化・削除時は Undo）、設定済みリレー Actor の署名付き転送アクティビティおよび LitePub 形式の Announce ラッパーを受信・取り込みに対応しました。v0.8.8 では**スレッド表示**（投稿の時刻クリックで祖先チェーン・対象投稿・インデント付き返信ツリーを表示）、**ユーザープロフィールページ**（アバターや著者名クリックでプロフィール・投稿一覧・フォロー/フォロー解除・「メッセージ」）、**フォロー管理**（プロフィールのフォロー中／フォロワー一覧モーダル、フォロー解除、投稿者別投稿 API）を追加しました。v0.8.7 では**フィードバックコーナー＋管理画面のフィードバック管理**、**インスタンスお知らせ**、**通知の個別既読**、v0.8.6 では**プライベートなユーザーリスト**、**検索の保存**、**フィードごとのフィルター**、v0.8.5 では**下書き・予約投稿**（バックグラウンド自動公開、`scheduled_post` 通知、失敗時のエラー保持）と RSS / Atom フィードの **WebSub（PubSubHubbub）**（検証付き購読、HMAC-SHA256 署名付きプッシュ取り込み）、v0.8.4 ではローカルアカウント同士の**ダイレクトメッセージ（DM）**（1:1・グループDM 最大20人、未読バッジ、既読管理、添付、DM通知。ローカル専用で E2EE は今後）、v0.8.3 では**ブックマーク**、**ミュート・ブロック**、**フィードのポッドキャスト／メディア添付**、v0.8.2 では**投稿の編集履歴**、**カスタム連合タブの編集・並び替え**、**RSS / Atom フィードの OPML インポート/エクスポート**、**アカウントデータのエクスポート/インポート（移行・復元）**を追加しています。バージョンは **0.8.1、0.8.2、0.8.3、0.8.4 …** と進み、各アップデート内容は**更新履歴ページ**（`/updates`）と各バージョン専用ページ（`/updates/<version>`）、`GET /api/v1/updates` で公開されます。これまでに **カスタム連合タイムラインタブ**（KNOTIA / ActivityPub / Nostr / AT Protocol / RSS / Atom を選んで名前付きタブを保存）、**管理画面からのリレー管理**（ActivityPub リレー Inbox URL、Nostr WebSocket リレー、AT Protocol AppView / Jetstream URL）、**設定・管理コンソールの独立ウィンドウ表示**、**背景透過の新ロゴ**を追加しています。そのほか **投票**（ActivityPub `Question` / KNP `Vote` アクティビティと結果同期）、**引用投稿**（公開範囲は引用元より広くならず、`quote` / `embed.record` 対応）、**最大 25 MiB のメディアアップロード**（JPEG/PNG/GIF/WebP 画像、MP4/WebM 動画、MP3 音声。`/media/{id}` で配信）、**RSS / Atom フィード**（自動検出・条件付き GET・SSRF 対策・定期更新、`/feed.xml`・`/atom.xml`・`/users/{username}/feed.xml|atom.xml` の配信）、プロフィール編集・メディア・投稿編集、管理コンソール・モデレーション・検索、**ActivityPub Actor**（WebFinger、署名付き inbox/outbox、HTTP Signatures、Follow / Create / Update / Delete / Accept / Like / Announce / EmojiReact / Reply）、**KNP v0.1**（永続リトライ・dead-letter 表示）、**アカウント認証**（パスワード、セッション、API トークン、パスキー/WebAuthn、最初のアカウント = 管理者）、JSON スナップショットまたは任意の PostgreSQL 永続化、SSE リアルタイム更新、**Nostr**（リレー同期、クライアント署名イベント、NIP-07/NIP-46 署名）、**AT Protocol**（公開 AppView 読み取り + Bluesky OAuth またはアプリパスワードによる PDS 書き込み）に対応しています。実インスタンス（Mastodon / Misskey）・実リレー・実 WebAuthn での検証、正規化された PostgreSQL スキーマはロードマップ上でこれから対応します。[docs/roadmap.md](docs/roadmap.md) と [specifications/core/updates.md](specifications/core/updates.md) を参照してください。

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
├── Dockerfile / docker-compose.yml / .env.example
├── docs/                       manifesto, architecture, roadmap, glossary, self-hosting
├── specifications/             core / federation (KNP) / interoperability 仕様
├── server/                     Go コア + HTTP API + KNP（モジュラーモノリス）
├── adapters/                   activitypub, nostr, atproto
├── web/                        SvelteKit Web クライアント
├── sdk/                        TypeScript クライアント SDK
├── deploy/                     デプロイ例（Cloudflare Tunnel）
├── .github/                    CI（Go テスト / Web ビルド / SDK チェック / Docker ビルド）
└── scripts/                    開発補助（公開ミラー同期など）
```

## クイックスタート（Docker でセルフホスト）

誰でも自分の KNOTIA インスタンスを立てられます。1 つのコンテナが Web UI・REST API・KNP エンドポイントをすべて配信します。

```bash
cp .env.example .env
# .env を編集: KNOTIA_DOMAIN / KNOTIA_INSTANCE_URL / KNOTIA_CORS_ORIGIN を
# 公開ホスト名に合わせる（例: knotia.example.com）
docker compose up -d --build
# → http://localhost:8787（HTTPS は Cloudflare Tunnel やリバースプロキシで終端）
```

Cloudflare Tunnel / Caddy / Nginx の設定、アップグレード、バックアップ、2 インスタンス連携の手順は [docs/self-hosting.md](docs/self-hosting.md) を参照してください。

## クイックスタート（開発）

必要環境: Go 1.26+ / Node.js 20+

```bash
# 1. API サーバーをデモデータ付きで起動（シミュレートされた連合データ）
go run ./server/cmd/knotia -demo
# → API は http://127.0.0.1:8787

# 2. Web クライアントの dev server を起動（/api, /knp, /.well-known を :8787 にプロキシ）
cd web
npm install
npm run dev
# → http://127.0.0.1:5173
```

Go バイナリから Web UI も直接配信する（単一サービス）場合は、先にビルドします:

```bash
cd web && npm install && npm run build && cd ..
go run ./server/cmd/knotia -demo
# → Web UI + API を http://127.0.0.1:8787 で配信
```

最初に登録したアカウントがインスタンスの管理者になります。`-demo` では **`suiren` / `knotia-demo`** でログインできます（アカウント等は `var/state.json` に永続化され、書き込み API にはセッション cookie または `Authorization: Bearer <token>` が必要です）。

主なエンドポイント:

```bash
curl http://127.0.0.1:8787/healthz
curl http://127.0.0.1:8787/api/v1/capabilities
curl http://127.0.0.1:8787/api/v1/timeline

# KNP（KNOTIA Network Protocol）
curl http://127.0.0.1:8787/.well-known/knotia
curl http://127.0.0.1:8787/knp/v1/keys/main
```

### 設定（環境変数）

| 変数 | 既定値 | 説明 |
| --- | --- | --- |
| `KNOTIA_LISTEN_ADDR` | `127.0.0.1:8787` | HTTP 待ち受けアドレス |
| `KNOTIA_DOMAIN` | `social.example` | ローカルハンドルのドメイン（`@user@domain`） |
| `KNOTIA_INSTANCE_URL` | `http://<listen-addr>` | KNP Discovery で広告する公開ベース URL（本番では `https://<domain>` を指定） |
| `KNOTIA_WEB_DIR` | `web/build`（存在する場合） | Go サーバーが配信する Web クライアントのビルドディレクトリ |
| `KNOTIA_KNP_KEY_FILE` | `var/knp-key.json` | Ed25519 インスタンス鍵ファイル（初回起動時に生成。コミットしないこと） |
| `KNOTIA_STATE_FILE` | `var/state.json` | 永続化スナップショット（アカウント・投稿・セッション）。空文字で永続化を無効化 |
| `KNOTIA_CONFIG_FILE` | `var/settings.json` | 管理画面から編集する設定ファイル。値は環境変数の既定値より優先（要再起動項目は次回起動時に反映） |
| `KNOTIA_MEDIA_STORAGE` | `local`（`KNOTIA_S3_ENDPOINT` 設定時は `s3`） | メディア保存先: `local` または `s3` |
| `KNOTIA_MEDIA_DIR` | `var/media` | ローカル保存時のアップロードメディア（アバター・投稿添付）の保存先。`/media/{id}` で配信 |
| `KNOTIA_S3_ENDPOINT` | 未設定 | S3 互換エンドポイント。設定すると `KNOTIA_MEDIA_DIR` ではなくオブジェクトストレージへ保存（パス形式・SigV4） |
| `KNOTIA_S3_BUCKET` | 未設定 | メディア保存先 S3 バケット（`KNOTIA_S3_ENDPOINT` と併用必須） |
| `KNOTIA_S3_ACCESS_KEY` / `KNOTIA_S3_SECRET_KEY` | 未設定 | S3 認証情報（`KNOTIA_S3_ENDPOINT` と併用必須） |
| `KNOTIA_S3_REGION` | `us-east-1` | S3 署名リージョン（Cloudflare R2 では `auto` など） |
| `KNOTIA_S3_PREFIX` | `knotia/` | S3 バケット内のキープレフィックス |
| `KNOTIA_EDIT_WINDOW` | 未設定（無制限） | `24h` などの Go duration。作成から指定時間を過ぎたネイティブ投稿の編集を `403 edit_window_expired` で拒否 |
| `KNOTIA_FEEDS_ALLOW_PRIVATE` | 未設定 | `1` でループバック・プライベートアドレスの RSS/Atom 購読を許可（SSRF 防止のため既定でブロック） |
| `KNOTIA_ADAPTER_PLUGINS` | 未設定 | カスタムプロトコル向け外部 HTTP アダプタプラグインを定義した JSON ファイルのパス（specs/interoperability/adapter-plugins.md 参照） |
| `KNOTIA_NOSTR_RELAYS` | 既定の公開リレー | 読み取り・グローバルノート取り込み・クライアント署名イベント配信に使う Nostr リレー URL（カンマ区切り） |
| `KNOTIA_ATPROTO_JETSTREAM` | `wss://jetstream2.us-east.bsky.network/subscribe` | `ws://` / `wss://` の AT Protocol リレー未登録時に AT Protocol 受信取り込みで使う Jetstream エンドポイント |
| `KNOTIA_CONCRNT_SERVERS` | `https://ariake.concrnt.net` | Concrnt サーバーが未登録のときに公開読み取り・コミュニティタイムライン取り込みで使うサーバー URL（カンマ区切り） |
| `KNOTIA_RPID` | `KNOTIA_DOMAIN` | パスキー（WebAuthn）の Relying Party ID |
| `KNOTIA_RP_ORIGINS` | `KNOTIA_INSTANCE_URL` | 許可する WebAuthn Origin（カンマ区切り） |
| `KNOTIA_DATABASE_URL` | 未設定 | 任意の PostgreSQL URL。設定時は JSON ファイルではなく `knotia_state` テーブルに永続化 |
| `KNOTIA_CORS_ORIGIN` | `http://127.0.0.1:5173` | 許可するブラウザー Origin（`*` で全許可） |
| `KNOTIA_DEMO` | 未設定 | `1` でデモデータを投入 |

### KNOTIA Network Protocol（KNP）

KNP は KNOTIA 独自のフェデレーションプロトコルです（[specifications/federation/knp-0001.md](specifications/federation/knp-0001.md)）:

- `GET /.well-known/knotia` — Discovery ドキュメント（バージョン、ドメイン、鍵、Inbox、Capabilities）
- `GET /knp/v1/keys/main` — インスタンス公開鍵
- `POST /knp/v1/inbox` — 署名付き Inbox（HTTP Signature + Activity 埋め込み署名）
- `GET /knp/v1/users/{idOrHandle}` / `/knp/v1/objects/{id}` / `/knp/v1/followers/{id}`

2 つのローカルインスタンスを連携させるには、それぞれ別ポート・別 `KNOTIA_DOMAIN` で起動し、`KNOTIA_LISTEN_ADDR` と `KNOTIA_INSTANCE_URL` を設定します。別インスタンスのユーザーをフォローするには `knotia:` プレフィックス付きの識別子を使います:

```bash
curl -X POST http://127.0.0.1:8788/api/v1/follows \
  -H 'Content-Type: application/json' \
  -d '{"account_id":"<your account id>","target":"knotia:@alice@127.0.0.1:8787"}'
```

> **ドメインは最初に決める。** ハンドル（`@user@domain`）、KNP の keyId、ActivityPub の Actor ID はすべてインスタンスのドメインに紐づきます。ActivityPub では Actor のドメインを後から変更できないため、本番ドメインは連合を始める前に確定してください。テスト用ドメインは使い捨てとして扱うのが安全です。

## ドキュメント

- [docs/self-hosting.md](docs/self-hosting.md) — セルフホスト手順（Docker / Cloudflare Tunnel / リバースプロキシ / 連携テスト）
- [docs/manifesto.md](docs/manifesto.md) — 理念
- [docs/architecture.md](docs/architecture.md) — システムアーキテクチャと設計判断
- [docs/roadmap.md](docs/roadmap.md) — マイルストーン
- [docs/glossary.md](docs/glossary.md) — 用語集
- [specifications/README.md](specifications/README.md) — 仕様書一覧とバージョニング規約

## ライセンス

AGPL-3.0（[LICENSE](LICENSE) を参照）。
