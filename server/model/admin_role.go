package model

import "strings"

// Administrator scopes (v0.8.62). A full admin ("admin") holds every scope;
// "moderator" and "operator" are scoped admin roles. Scopes are checked per
// admin API request on the server and drive the admin console navigation.
const (
	ScopeOverview       = "overview"
	ScopeUsersRead      = "users.read"
	ScopeUsersWrite     = "users.write"
	ScopeUsersRole      = "users.role"
	ScopeUsersRevoke    = "users.revoke"
	ScopeUsersReset     = "users.reset"
	ScopeUsersAnonymize = "users.anonymize"
	ScopeReports        = "reports"
	ScopeFeedback       = "feedback"
	ScopeRegistration   = "registration"
	ScopeFederation     = "federation"
	ScopeDeliveries     = "deliveries"
	ScopeSettingsRead   = "settings.read"
	ScopeSettingsWrite  = "settings.write"
	ScopeSettingsDanger = "settings.danger"
	ScopeAnnouncements  = "announcements"
	ScopeAudit          = "audit"
)

// AllAdminScopes is the canonical scope list in display order.
var AllAdminScopes = []string{
	ScopeOverview,
	ScopeUsersRead,
	ScopeUsersWrite,
	ScopeUsersRole,
	ScopeUsersRevoke,
	ScopeUsersReset,
	ScopeUsersAnonymize,
	ScopeReports,
	ScopeFeedback,
	ScopeRegistration,
	ScopeFederation,
	ScopeDeliveries,
	ScopeSettingsRead,
	ScopeSettingsWrite,
	ScopeSettingsDanger,
	ScopeAnnouncements,
	ScopeAudit,
}

var roleScopes = map[string][]string{
	RoleAdmin: AllAdminScopes,
	RoleModerator: {
		ScopeOverview,
		ScopeUsersRead,
		ScopeUsersWrite,
		ScopeUsersRevoke,
		ScopeReports,
		ScopeFeedback,
		ScopeAudit,
	},
	RoleOperator: {
		ScopeOverview,
		ScopeUsersRead,
		ScopeRegistration,
		ScopeFederation,
		ScopeDeliveries,
		ScopeSettingsRead,
		ScopeSettingsWrite,
		ScopeAnnouncements,
		ScopeAudit,
	},
}

// IsAdminRole reports whether role grants access to the admin console
// (admin, moderator or operator).
func IsAdminRole(role string) bool {
	_, ok := roleScopes[strings.ToLower(strings.TrimSpace(role))]
	return ok
}

// NormalizeRole validates and normalises an account role name.
func NormalizeRole(raw string) (string, bool) {
	role := strings.ToLower(strings.TrimSpace(raw))
	switch role {
	case RoleAdmin, RoleModerator, RoleOperator, RoleUser:
		return role, true
	default:
		return "", false
	}
}

// AdminScopes returns the concrete scopes granted to role. Non-admin roles
// return nil.
func AdminScopes(role string) []string {
	scopes, ok := roleScopes[strings.ToLower(strings.TrimSpace(role))]
	if !ok {
		return nil
	}
	out := make([]string, len(scopes))
	copy(out, scopes)
	return out
}

// RoleHasScope reports whether role grants scope. Full admins implicitly hold
// every scope; unknown roles hold none.
func RoleHasScope(role, scope string) bool {
	role = strings.ToLower(strings.TrimSpace(role))
	if role == RoleAdmin {
		return true
	}
	scopes, ok := roleScopes[role]
	if !ok {
		return false
	}
	for _, s := range scopes {
		if s == scope {
			return true
		}
	}
	return false
}

// AdminScopeLabels maps scope identifiers to short Japanese labels used by the
// admin console.
func AdminScopeLabels(scopes []string) []string {
	labels := map[string]string{
		ScopeOverview:       "概要",
		ScopeUsersRead:      "ユーザー閲覧",
		ScopeUsersWrite:     "ユーザー停止・メモ",
		ScopeUsersRole:      "ロール変更",
		ScopeUsersRevoke:    "セッション・トークン失効",
		ScopeUsersReset:     "パスワード再設定",
		ScopeUsersAnonymize: "アカウント匿名化",
		ScopeReports:        "通報対応・投稿削除",
		ScopeFeedback:       "フィードバック対応",
		ScopeRegistration:   "登録・招待",
		ScopeFederation:     "連合ポリシー・リレー",
		ScopeDeliveries:     "配信ログ",
		ScopeSettingsRead:   "設定閲覧・プラグイン閲覧",
		ScopeSettingsWrite:  "設定変更・プラグイン管理",
		ScopeSettingsDanger: "バックアップ・復元・鍵ローテーション",
		ScopeAnnouncements:  "お知らせ管理",
		ScopeAudit:          "監査ログ",
	}
	out := make([]string, 0, len(scopes))
	for _, s := range scopes {
		if label, ok := labels[s]; ok {
			out = append(out, label)
		}
	}
	return out
}
