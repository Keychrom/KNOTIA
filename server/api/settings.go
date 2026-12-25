package api

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/interop"
)

type settingDef struct {
	Group       string
	Key         string
	Env         string
	Label       string
	Description string
	Type        string // string | password | bool | duration | int | select
	Options     []string
	Runtime     bool
	Required    bool
	Warning     string
}

func adminSettingDefs() []settingDef {
	return []settingDef{
		// サーバー
		{Group: "サーバー・アクセス", Key: "listen_addr", Env: "KNOTIA_LISTEN_ADDR", Label: "待ち受けアドレス", Description: "HTTP サーバーの listen アドレス（例: 127.0.0.1:8787）。変更後は再起動が必要です。", Type: "string", Runtime: false, Required: true},
		{Group: "サーバー・アクセス", Key: "domain", Env: "KNOTIA_DOMAIN", Label: "ドメイン", Description: "ローカルハンドル @user@domain に使うドメイン。", Type: "string", Runtime: false, Required: true, Warning: "ActivityPub の Actor ID やハンドルに使われます。連合開始後の変更は推奨されません。"},
		{Group: "サーバー・アクセス", Key: "instance_url", Env: "KNOTIA_INSTANCE_URL", Label: "公開ベース URL", Description: "KNP Discovery や外部リンクに使う公開 URL（例: https://knotia.example.com）。", Type: "string", Runtime: false, Required: true},
		{Group: "サーバー・アクセス", Key: "cors_origin", Env: "KNOTIA_CORS_ORIGIN", Label: "CORS 許可 Origin", Description: "ブラウザーからの API 呼び出しを許可する Origin（* で全許可）。空欄で CORS 無効。", Type: "string", Runtime: true},
		{Group: "サーバー・アクセス", Key: "web_dir", Env: "KNOTIA_WEB_DIR", Label: "Web クライアント配信ディレクトリ", Description: "Go サーバーが配信するビルド済み Web UI のディレクトリ。空欄で自動検出（web/build）。", Type: "string", Runtime: false},
		{Group: "サーバー・アクセス", Key: "knp_key_file", Env: "KNOTIA_KNP_KEY_FILE", Label: "KNP インスタンス鍵ファイル", Description: "Ed25519 インスタンス鍵の保存先。", Type: "string", Runtime: false, Required: true},
		{Group: "サーバー・アクセス", Key: "maintenance_mode", Env: "KNOTIA_MAINTENANCE_MODE", Label: "メンテナンスモード", Description: "有効にすると一般ユーザーの書き込み操作（投稿・編集・DM等）を一時停止します。管理者は引き続き操作でき、閲覧とログインも可能です。", Type: "bool", Runtime: true},
		{Group: "サーバー・アクセス", Key: "maintenance_message", Env: "KNOTIA_MAINTENANCE_MESSAGE", Label: "メンテナンス時の案内文", Description: "メンテナンスモード中にユーザーへ表示するメッセージ（最大300文字）。空欄で既定の案内文を使用します。", Type: "string", Runtime: true},
		// 永続化
		{Group: "永続化", Key: "state_file", Env: "KNOTIA_STATE_FILE", Label: "状態スナップショットファイル", Description: "JSON 状態スナップショットのパス。空欄でファイル永続化を無効化（PostgreSQL 使用時を除く）。", Type: "string", Runtime: false, Warning: "変更すると次回起動時に別の状態ファイルを読み込みます。既存データは移動されません。"},
		{Group: "永続化", Key: "database_url", Env: "KNOTIA_DATABASE_URL", Label: "PostgreSQL URL", Description: "設定すると JSON ファイルではなく knotia_state テーブルへスナップショットを保存します。", Type: "password", Runtime: false, Warning: "再起動後に反映されます。"},
		// メディア
		{Group: "メディア", Key: "media_storage", Env: "KNOTIA_MEDIA_STORAGE", Label: "ストレージ種別", Description: "メディアの保存先。local は KNOTIA_MEDIA_DIR、s3 は S3 互換オブジェクトストレージを使用します。", Type: "select", Options: []string{"local", "s3"}, Runtime: true, Required: true},
		{Group: "メディア", Key: "media_dir", Env: "KNOTIA_MEDIA_DIR", Label: "ローカル保存ディレクトリ", Description: "media_storage=local のときの保存先。", Type: "string", Runtime: true},
		{Group: "メディア", Key: "s3_endpoint", Env: "KNOTIA_S3_ENDPOINT", Label: "S3 エンドポイント", Description: "S3 互換エンドポイント（http/https）。空欄で S3 未設定。", Type: "string", Runtime: true},
		{Group: "メディア", Key: "s3_bucket", Env: "KNOTIA_S3_BUCKET", Label: "S3 バケット", Description: "メディア保存先バケット。", Type: "string", Runtime: true},
		{Group: "メディア", Key: "s3_access_key", Env: "KNOTIA_S3_ACCESS_KEY", Label: "S3 アクセスキー", Description: "S3 認証用アクセスキー。", Type: "string", Runtime: true},
		{Group: "メディア", Key: "s3_secret_key", Env: "KNOTIA_S3_SECRET_KEY", Label: "S3 シークレットキー", Description: "S3 認証用シークレットキー。", Type: "password", Runtime: true},
		{Group: "メディア", Key: "s3_region", Env: "KNOTIA_S3_REGION", Label: "S3 リージョン", Description: "S3 署名リージョン（例: us-east-1, auto）。", Type: "string", Runtime: true},
		{Group: "メディア", Key: "s3_prefix", Env: "KNOTIA_S3_PREFIX", Label: "S3 キープレフィックス", Description: "バケット内の保存先プレフィックス（例: knotia/）。", Type: "string", Runtime: true},
		// 連合・フィード
		{Group: "連合・フィード", Key: "nostr_relays", Env: "KNOTIA_NOSTR_RELAYS", Label: "既定 Nostr リレー", Description: "管理画面のリレーに Nostr が未登録のときに使う WebSocket リレー（カンマ区切り）。空欄で組み込み既定値。", Type: "string", Runtime: true},
		{Group: "連合・フィード", Key: "atproto_jetstream", Env: "KNOTIA_ATPROTO_JETSTREAM", Label: "既定 AT Protocol Jetstream", Description: "ws/wss の AT Protocol リレー未登録時に使う Jetstream エンドポイント。", Type: "string", Runtime: true},
		{Group: "連合・フィード", Key: "concrnt_servers", Env: "KNOTIA_CONCRNT_SERVERS", Label: "既定 Concrnt サーバー", Description: "管理画面のリレーに Concrnt サーバーが未登録のときに使うサーバー URL（カンマ区切り、例: https://ariake.concrnt.net）。", Type: "string", Runtime: true},
		{Group: "連合・フィード", Key: "matrix_homeserver", Env: "KNOTIA_MATRIX_HOMESERVER", Label: "既定 Matrix ホームサーバー", Description: "管理画面のリレーに Matrix ホームサーバーが未登録のときに使う URL（既定: https://matrix.org）。", Type: "string", Runtime: true},
		{Group: "連合・フィード", Key: "matrix_access_token", Env: "KNOTIA_MATRIX_ACCESS_TOKEN", Label: "Matrix アクセストークン", Description: "Matrix の公開ルームメッセージ読み取りに使うアクセストークン。未設定時はゲスト登録を試行します。", Type: "password", Runtime: true},
		{Group: "連合・フィード", Key: "feeds_allow_private", Env: "KNOTIA_FEEDS_ALLOW_PRIVATE", Label: "プライベートアドレスの RSS/Atom を許可", Description: "有効にするとローカル・プライベート IP のフィード購読を許可します（SSRF 対策のため既定は無効）。", Type: "bool", Runtime: true},
		{Group: "連合・フィード", Key: "adapter_plugins", Env: "KNOTIA_ADAPTER_PLUGINS", Label: "アダプタプラグイン設定ファイル", Description: "外部 HTTP アダプタプラグインの設定ファイルパス。空欄時は var/adapter-plugins.json を使用します。通常は管理画面の「プラグイン」タブから編集・即時反映できます。", Type: "string", Runtime: false, Warning: "保存先パスの変更は再起動後に反映されます。"},
		{Group: "連合・フィード", Key: "demo", Env: "KNOTIA_DEMO", Label: "デモデータを投入", Description: "起動時にシミュレートされたデモデータを投入します（開発用）。", Type: "bool", Runtime: false, Warning: "再起動後に反映されます。"},
		// 認証・投稿
		{Group: "認証・投稿", Key: "admin_reauth_required", Env: "KNOTIA_ADMIN_REAUTH_REQUIRED", Label: "危険操作の管理者再認証", Description: "有効にすると、バックアップ復元・アカウント匿名化・KNP 鍵ローテーション・メンテナンス切替・全設定リセット・孤立メディア削除の前に管理者パスワードでの再認証を要求します（再認証トークンは15分間有効）。", Type: "bool", Runtime: true},
		{Group: "認証・投稿", Key: "registration_policy", Env: "KNOTIA_REGISTRATION_POLICY", Label: "新規登録ポリシー", Description: "open=オープン / approval=承認制 / invite=招待制 / closed=新規登録お断り。保存直後に反映されます。", Type: "select", Options: []string{"open", "approval", "invite", "closed"}, Runtime: true, Required: true},
		{Group: "認証・投稿", Key: "two_factor_policy", Env: "KNOTIA_TWO_FACTOR_POLICY", Label: "2段階認証（TOTP）の必須ポリシー", Description: "off=必須にしない / admins=管理者ロール（admin・moderator・operator）に必須 / all=全アカウントに必須。必須対象のアカウントはログイン後に TOTP を登録するまで他の API を利用できません。下の「パスキーを第2要素として認める」が有効な場合、パスキー登録済みのアカウントは対象外になります。", Type: "select", Options: []string{"off", "admins", "all"}, Runtime: true, Required: true},
		{Group: "認証・投稿", Key: "two_factor_accept_passkey", Env: "KNOTIA_TWO_FACTOR_ACCEPT_PASSKEY", Label: "パスキーを第2要素として認める", Description: "有効にすると、パスキーを1つ以上登録済みのアカウントは2段階認証（TOTP）必須ポリシーを満たしているものとして扱います。パスワードログインでも TOTP 登録は求められません。", Type: "bool", Runtime: true},
		{Group: "認証・投稿", Key: "rpid", Env: "KNOTIA_RPID", Label: "パスキー RP ID", Description: "WebAuthn の Relying Party ID。空欄でドメインを使用。", Type: "string", Runtime: true, Warning: "変更すると既存のパスキーが使えなくなる場合があります。"},
		{Group: "認証・投稿", Key: "rp_origins", Env: "KNOTIA_RP_ORIGINS", Label: "パスキー許可 Origin", Description: "WebAuthn で許可する Origin（カンマ区切り）。空欄で公開ベース URL を使用。", Type: "string", Runtime: true},
		{Group: "認証・投稿", Key: "edit_window", Env: "KNOTIA_EDIT_WINDOW", Label: "投稿編集期限", Description: "Go duration 形式（例: 24h, 1h30m）。空欄または 0 で無制限。", Type: "duration", Runtime: true},
		// CAPTCHA・ボット対策
		{Group: "CAPTCHA・ボット対策", Key: "captcha_provider", Env: "KNOTIA_CAPTCHA_PROVIDER", Label: "CAPTCHA プロバイダー", Description: "none=無効 / recaptcha=Google reCAPTCHA（v2 または v3）/ turnstile=Cloudflare Turnstile。有効にするとログインと新規登録で CAPTCHA 認証が必要になります。", Type: "select", Options: []string{"none", "recaptcha", "turnstile"}, Runtime: true, Required: true},
		{Group: "CAPTCHA・ボット対策", Key: "captcha_recaptcha_mode", Env: "KNOTIA_CAPTCHA_RECAPTCHA_MODE", Label: "reCAPTCHA モード", Description: "recaptcha 選択時の方式。v2=チェックボックスウィジェット / v3=スコア評価（action でログイン・登録を検証）。", Type: "select", Options: []string{"v2", "v3"}, Runtime: true, Required: true},
		{Group: "CAPTCHA・ボット対策", Key: "captcha_site_key", Env: "KNOTIA_CAPTCHA_SITE_KEY", Label: "CAPTCHA サイトキー", Description: "ブラウザーに公開するサイトキー（reCAPTCHA または Turnstile の Site Key）。プロバイダー有効時は必須です。", Type: "string", Runtime: true},
		{Group: "CAPTCHA・ボット対策", Key: "captcha_secret_key", Env: "KNOTIA_CAPTCHA_SECRET_KEY", Label: "CAPTCHA シークレットキー", Description: "サーバー側の検証に使うシークレットキー。プロバイダー有効時は必須です。", Type: "password", Runtime: true},
		{Group: "CAPTCHA・ボット対策", Key: "captcha_min_score", Env: "KNOTIA_CAPTCHA_MIN_SCORE", Label: "reCAPTCHA v3 の最低スコア", Description: "recaptcha + v3 のときに受け入れる最低スコア。これ未満のトークンは拒否されます。", Type: "select", Options: []string{"0.1", "0.3", "0.5", "0.7", "0.9"}, Runtime: true, Required: true},
		// メール・SMTP
		{Group: "メール・SMTP", Key: "smtp_enabled", Env: "KNOTIA_SMTP_ENABLED", Label: "メール送信を有効にする", Description: "有効にすると、メールアドレスの確認コードやログイン通知メールを SMTP で送信します。オフの場合はメール関連 API が 503 mail_not_configured を返します。", Type: "bool", Runtime: true},
		{Group: "メール・SMTP", Key: "smtp_host", Env: "KNOTIA_SMTP_HOST", Label: "SMTP ホスト", Description: "SMTP サーバーのホスト名（例: smtp.example.com）。", Type: "string", Runtime: true},
		{Group: "メール・SMTP", Key: "smtp_port", Env: "KNOTIA_SMTP_PORT", Label: "SMTP ポート", Description: "SMTP サーバーのポート（1〜65535、既定 587）。", Type: "int", Runtime: true},
		{Group: "メール・SMTP", Key: "smtp_security", Env: "KNOTIA_SMTP_SECURITY", Label: "SMTP 接続方式", Description: "starttls=STARTTLS で暗号化（既定・通常 587）/ tls=最初から TLS（通常 465）/ none=暗号化なし（ローカルテスト用）。", Type: "select", Options: []string{"starttls", "tls", "none"}, Runtime: true, Required: true},
		{Group: "メール・SMTP", Key: "smtp_username", Env: "KNOTIA_SMTP_USERNAME", Label: "SMTP ユーザー名", Description: "SMTP AUTH のユーザー名。空欄で認証なし。", Type: "string", Runtime: true},
		{Group: "メール・SMTP", Key: "smtp_password", Env: "KNOTIA_SMTP_PASSWORD", Label: "SMTP パスワード", Description: "SMTP AUTH のパスワード。空欄で認証なし。", Type: "password", Runtime: true},
		{Group: "メール・SMTP", Key: "smtp_from", Env: "KNOTIA_SMTP_FROM", Label: "送信元アドレス (From)", Description: "メールの From に使うアドレス（例: no-reply@example.com）。空欄なら no-reply@<ドメイン> を使用します。", Type: "string", Runtime: true},
		// スパム対策
		{Group: "スパム対策", Key: "post_rate_limit_per_hour", Env: "KNOTIA_POST_RATE_LIMIT_HOUR", Label: "投稿レート制限（1時間あたり）", Description: "1アカウントが1時間に作成できる投稿・返信の上限です（0で無効、既定60）。上限を超えると 429 rate_limited と Retry-After を返します。管理者ロールは対象外です。", Type: "int", Runtime: true},
		{Group: "スパム対策", Key: "duplicate_post_window_minutes", Env: "KNOTIA_DUPLICATE_POST_WINDOW_MINUTES", Label: "重複投稿の検知時間（分）", Description: "同じ本文・コンテンツ警告の投稿を連続で拒否する期間です（0で無効、既定10分）。大文字小文字と空白の違いは同一とみなします。管理者ロールは対象外です。", Type: "int", Runtime: true},
		{Group: "スパム対策", Key: "new_account_link_days", Env: "KNOTIA_NEW_ACCOUNT_LINK_DAYS", Label: "新規アカウントのリンク禁止期間（日）", Description: "作成から指定日数未満のアカウントが投稿・返信にリンク（http://、https://、www.）を含めることを禁止します（0で無効、既定0）。管理者ロールは対象外です。", Type: "int", Runtime: true},
		{Group: "スパム対策", Key: "login_ip_failure_limit", Env: "KNOTIA_LOGIN_IP_FAILURE_LIMIT", Label: "同一IPのログイン失敗上限", Description: "同じ IP から一定時間内にログイン失敗がこの回数に達すると、ウィンドウ経過までログインを 429 rate_limited で拒否します（0で無効、既定30回）。", Type: "int", Runtime: true},
		{Group: "スパム対策", Key: "login_ip_failure_window_minutes", Env: "KNOTIA_LOGIN_IP_FAILURE_WINDOW_MINUTES", Label: "ログイン失敗集計ウィンドウ（分）", Description: "同一IPのログイン失敗を数える期間です（既定15分、0で無効、最大1440分）。", Type: "int", Runtime: true},
		// 外部サービス連携
		{Group: "外部サービス連携", Key: "linoa_client_id", Env: "KNOTIA_LINOA_CLIENT_ID", Label: "Linoa OAuth クライアント ID", Description: "Linoa の Developer apps で発行した public クライアントの client_id。ユーザーが接続画面で個別指定することもできます。", Type: "string", Runtime: true},
		{Group: "外部サービス連携", Key: "linoa_default_server", Env: "KNOTIA_LINOA_DEFAULT_SERVER", Label: "Linoa 既定サーバー URL", Description: "接続画面に初期表示する Linoa サーバー URL（例: https://linoa.example）。", Type: "string", Runtime: true},
		{Group: "外部サービス連携", Key: "linoa_redirect_uri", Env: "KNOTIA_LINOA_REDIRECT_URI", Label: "Linoa OAuth リダイレクト URI", Description: "Linoa アプリに登録するコールバック URL。空欄なら公開ベース URL + /api/v1/integrations/linoa/callback。", Type: "string", Runtime: true},
		{Group: "外部サービス連携", Key: "fluxer_default_server", Env: "KNOTIA_FLUXER_DEFAULT_SERVER", Label: "Fluxer 既定サーバー URL", Description: "Fluxer 接続画面に初期表示するサーバー URL（例: https://fluxer.com）。", Type: "string", Runtime: true},
		{Group: "外部サービス連携", Key: "zulip_default_server", Env: "KNOTIA_ZULIP_DEFAULT_SERVER", Label: "Zulip 既定サーバー URL", Description: "Zulip 接続画面に初期表示するサーバー URL（例: https://your-org.zulipchat.com）。", Type: "string", Runtime: true},
		{Group: "外部サービス連携", Key: "atproto_persist_sessions", Env: "KNOTIA_ATPROTO_PERSIST_SESSIONS", Label: "AT Protocol のログインを記憶", Description: "有効にすると AT Protocol OAuth のリフレッシュトークンと DPoP 鍵をサーバー側の状態データに保存し、KNOTIA の再起動後も自動で復元・更新します。アプリパスワードのセッションは保存されません。無効にすると保存済みの OAuth セッションは削除されます。", Type: "bool", Runtime: true},
		// 通知・Web Push
		{Group: "通知・Web Push", Key: "web_push_enabled", Env: "KNOTIA_WEB_PUSH_ENABLED", Label: "Web Push 通知を有効にする", Description: "有効にすると、ユーザーはブラウザー／PWA で Web Push 通知を購読できます。無効にすると新規購読と通知送信を停止します（既存の購読情報は保持されます）。", Type: "bool", Runtime: true},
		{Group: "通知・Web Push", Key: "web_push_vapid_subject", Env: "KNOTIA_WEB_PUSH_SUBJECT", Label: "VAPID 連絡先 (sub)", Description: "Web Push 認証で使用する連絡先。mailto:admin@example.com または https://example.com 形式。空欄で mailto:admin@<ドメイン> を使用します。", Type: "string", Runtime: true},
		// 監視・メトリクス
		{Group: "監視・メトリクス", Key: "metrics_enabled", Env: "KNOTIA_METRICS_ENABLED", Label: "Prometheus メトリクスを有効にする", Description: "有効にすると GET /metrics で Prometheus 形式のメトリクスを公開します。無効にすると 404 を返します。", Type: "bool", Runtime: true},
		{Group: "監視・メトリクス", Key: "metrics_token", Env: "KNOTIA_METRICS_TOKEN", Label: "メトリクス取得トークン", Description: "設定すると /metrics の取得に Authorization: Bearer <token> または X-Metrics-Token ヘッダーが必要になります。空欄なら認証なしで公開します。", Type: "password", Runtime: true},
	}
}

type settingsViewItem struct {
	Key         string   `json:"key"`
	Env         string   `json:"env"`
	Label       string   `json:"label"`
	Description string   `json:"description"`
	Type        string   `json:"type"`
	Options     []string `json:"options,omitempty"`
	Runtime     bool     `json:"runtime"`
	Required    bool     `json:"required"`
	Warning     string   `json:"warning,omitempty"`
	Value       string   `json:"value"`
	Default     string   `json:"default"`
	Source      string   `json:"source"`
}

type settingsGroup struct {
	Name  string             `json:"name"`
	Items []settingsViewItem `json:"items"`
}

func (s *Server) effectiveSettings() map[string]string {
	out := make(map[string]string, len(s.settingsDefaults))
	for k, v := range s.settingsDefaults {
		out[k] = v
	}
	if s.settingsStore != nil {
		for k, v := range s.settingsStore.All() {
			out[k] = v
		}
	}
	return out
}

func (s *Server) settingsResponse() map[string]any {
	effective := s.effectiveSettings()
	stored := map[string]string{}
	if s.settingsStore != nil {
		stored = s.settingsStore.All()
	}
	groups := make([]settingsGroup, 0)
	idx := map[string]int{}
	for _, def := range adminSettingDefs() {
		value := effective[def.Key]
		source := "default"
		if _, ok := stored[def.Key]; ok {
			source = "config"
		} else if os.Getenv(def.Env) != "" {
			source = "env"
		}
		item := settingsViewItem{
			Key: def.Key, Env: def.Env, Label: def.Label, Description: def.Description,
			Type: def.Type, Options: def.Options, Runtime: def.Runtime, Required: def.Required,
			Warning: def.Warning, Value: value, Default: s.settingsDefaults[def.Key], Source: source,
		}
		gi, ok := idx[def.Group]
		if !ok {
			gi = len(groups)
			idx[def.Group] = gi
			groups = append(groups, settingsGroup{Name: def.Group})
		}
		groups[gi].Items = append(groups[gi].Items, item)
	}
	configFile := ""
	if s.settingsStore != nil {
		configFile = s.settingsStore.Path()
	}
	return map[string]any{
		"config_file": configFile,
		"groups":      groups,
		"values":      effective,
		"count":       len(adminSettingDefs()),
	}
}

func (s *Server) handleAdminGetSettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.settingsResponse())
}

func normalizeSettingValue(def settingDef, raw string) (string, error) {
	v := strings.TrimSpace(raw)
	switch def.Type {
	case "bool":
		switch strings.ToLower(v) {
		case "1", "true", "yes", "on":
			return "true", nil
		case "0", "false", "no", "off", "":
			return "false", nil
		default:
			return "", newInvalidInput(fmt.Sprintf("%s must be true or false", def.Key))
		}
	case "duration":
		if v == "" {
			return "", nil
		}
		d, err := time.ParseDuration(v)
		if err != nil || d < 0 {
			return "", newInvalidInput(fmt.Sprintf("%s must be a non-negative Go duration (for example 24h)", def.Key))
		}
		return v, nil
	case "int":
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return "", newInvalidInput(fmt.Sprintf("%s must be a non-negative integer", def.Key))
		}
		min, max := 0, 1000000
		switch def.Key {
		case "post_rate_limit_per_hour":
			max = maxPostRateLimitPerHour
		case "duplicate_post_window_minutes":
			max = maxDuplicatePostWindowMinutes
		case "new_account_link_days":
			max = maxNewAccountLinkRestrictionDays
		case "login_ip_failure_limit":
			max = 1000
		case "login_ip_failure_window_minutes":
			max = 1440
		case "smtp_port":
			min, max = 1, 65535
		}
		if n < min || n > max {
			return "", newInvalidInput(fmt.Sprintf("%s must be between %d and %d", def.Key, min, max))
		}
		return strconv.Itoa(n), nil
	case "select":
		if v == "" {
			return "", newInvalidInput(fmt.Sprintf("%s is required", def.Key))
		}
		allowed := false
		for _, opt := range def.Options {
			if v == opt {
				allowed = true
				break
			}
		}
		if !allowed {
			return "", newInvalidInput(fmt.Sprintf("%s must be one of %s", def.Key, strings.Join(def.Options, ", ")))
		}
		return v, nil
	}
	if def.Required && v == "" {
		return "", newInvalidInput(fmt.Sprintf("%s is required", def.Key))
	}
	switch def.Key {
	case "listen_addr":
		if _, _, err := net.SplitHostPort(v); err != nil {
			return "", newInvalidInput("listen_addr must be host:port (for example 127.0.0.1:8787)")
		}
	case "domain":
		if strings.ContainsAny(v, "/ :") {
			return "", newInvalidInput("domain must be a hostname without scheme or port")
		}
	case "instance_url", "s3_endpoint", "linoa_default_server", "linoa_redirect_uri", "fluxer_default_server", "zulip_default_server":
		if v != "" {
			u, err := url.Parse(v)
			if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
				return "", newInvalidInput(fmt.Sprintf("%s must be an http:// or https:// URL", def.Key))
			}
		}
	case "atproto_jetstream":
		if v != "" {
			u, err := url.Parse(v)
			if err != nil || u.Host == "" || (u.Scheme != "ws" && u.Scheme != "wss") {
				return "", newInvalidInput("atproto_jetstream must be a ws:// or wss:// URL")
			}
		}
	}
	return v, nil
}

func (s *Server) handleAdminUpdateSettings(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if s.settingsStore == nil {
		s.writeError(w, newAPIError(http.StatusNotImplemented, "not_implemented", "admin settings are not configured"))
		return
	}
	var req struct {
		Values map[string]string `json:"values"`
	}
	if err := s.decodeJSON(r, &req); err != nil {
		s.writeError(w, err)
		return
	}
	if len(req.Values) == 0 {
		s.writeError(w, newInvalidInput("values is required"))
		return
	}
	defs := adminSettingDefs()
	byKey := make(map[string]settingDef, len(defs))
	for _, def := range defs {
		byKey[def.Key] = def
	}
	old := s.settingsStore.All()
	candidate := make(map[string]string, len(old))
	for k, v := range old {
		candidate[k] = v
	}
	changed := make([]string, 0, len(req.Values))
	for key, raw := range req.Values {
		def, exists := byKey[key]
		if !exists {
			s.writeError(w, newInvalidInput(fmt.Sprintf("unknown setting %q", key)))
			return
		}
		normalized, err := normalizeSettingValue(def, raw)
		if err != nil {
			s.writeError(w, err)
			return
		}
		if normalized == s.settingsDefaults[key] {
			delete(candidate, key)
		} else {
			candidate[key] = normalized
		}
		changed = append(changed, key)
	}
	touchesCaptcha := false
	for _, key := range []string{"captcha_provider", "captcha_site_key", "captcha_secret_key"} {
		if _, ok := req.Values[key]; ok {
			touchesCaptcha = true
		}
	}
	if touchesCaptcha {
		effectiveValue := func(key string) string {
			if v, ok := candidate[key]; ok {
				return strings.TrimSpace(v)
			}
			return strings.TrimSpace(s.settingsDefaults[key])
		}
		provider := strings.ToLower(effectiveValue("captcha_provider"))
		if (provider == "recaptcha" || provider == "turnstile") &&
			(effectiveValue("captcha_site_key") == "" || effectiveValue("captcha_secret_key") == "") {
			s.writeError(w, newInvalidInput("captcha_site_key and captcha_secret_key are required when captcha_provider is recaptcha or turnstile"))
			return
		}
	}
	if err := s.settingsStore.Replace(candidate); err != nil {
		s.writeError(w, fmt.Errorf("save settings: %w", err))
		return
	}
	if s.settingsApply != nil {
		effective := make(map[string]string, len(s.settingsDefaults)+len(candidate))
		for k, v := range s.settingsDefaults {
			effective[k] = v
		}
		for k, v := range candidate {
			effective[k] = v
		}
		if err := s.settingsApply(effective); err != nil {
			_ = s.settingsStore.Replace(old)
			s.writeError(w, fmt.Errorf("%w: %s", interop.ErrInvalidInput, err.Error()))
			return
		}
	}
	s.audit(current, "settings.update", "instance", "", strings.Join(changed, ", "))
	s.hub.publish("refresh", map[string]any{"topic": "settings"})
	writeJSON(w, http.StatusOK, s.settingsResponse())
}
