package atproto

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
)

// SessionPersistence stores AT Protocol OAuth sessions across restarts. The
// KNOTIA store implements this interface; records contain sensitive tokens and
// the DPoP private key and must never be exposed by APIs.
type SessionPersistence interface {
	SaveATProtoSession(*model.ATProtoSession) error
	DeleteATProtoSession(accountID string) error
	ListATProtoSessions() []model.ATProtoSession
}

// SetSessionPersistence attaches the backing store for OAuth session
// persistence. It does not change whether persistence is enabled.
func (a *Adapter) SetSessionPersistence(p SessionPersistence) {
	a.persistMu.Lock()
	a.persistence = p
	a.persistMu.Unlock()
}

// SetPersistSessions enables or disables persistence of OAuth sessions.
// Disabling removes all persisted records; enabling immediately saves any
// active OAuth sessions. App-password sessions are never persisted.
func (a *Adapter) SetPersistSessions(enabled bool) {
	a.persistMu.Lock()
	a.persistSessions = enabled
	p := a.persistence
	a.persistMu.Unlock()
	if p == nil {
		return
	}
	if !enabled {
		a.mu.Lock()
		for _, sess := range a.sessions {
			if sess != nil && sess.OAuth {
				sess.Persisted = false
			}
		}
		a.mu.Unlock()
		for _, rec := range p.ListATProtoSessions() {
			_ = p.DeleteATProtoSession(rec.AccountID)
		}
		return
	}
	a.persistActiveOAuthSessions()
}

// PersistSessionsEnabled reports whether OAuth session persistence is enabled.
func (a *Adapter) PersistSessionsEnabled() bool {
	a.persistMu.RLock()
	defer a.persistMu.RUnlock()
	return a.persistSessions && a.persistence != nil
}

// SessionPersisted reports whether an account's active OAuth session is
// currently persisted to the backing store.
func (a *Adapter) SessionPersisted(accountID string) bool {
	a.mu.RLock()
	sess := a.sessions[strings.TrimSpace(accountID)]
	persisted := sess != nil && sess.Persisted
	a.mu.RUnlock()
	return persisted && a.PersistSessionsEnabled()
}

// RestoreSessions loads persisted OAuth sessions, installs them in memory and
// refreshes access tokens that are expired or close to expiry. Invalid/revoked
// records are removed. Network failures keep the session so a later request
// can retry the refresh.
func (a *Adapter) RestoreSessions(ctx context.Context) (int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	a.persistMu.RLock()
	enabled := a.persistSessions
	p := a.persistence
	a.persistMu.RUnlock()
	if !enabled || p == nil {
		return 0, nil
	}
	records := p.ListATProtoSessions()
	restored := 0
	var errs []error
	for _, rec := range records {
		if ctx.Err() != nil {
			errs = append(errs, ctx.Err())
			break
		}
		accountID := strings.TrimSpace(rec.AccountID)
		if accountID == "" || rec.DID == "" || rec.PDS == "" || rec.RefreshToken == "" || rec.DPoPKey == "" {
			if accountID != "" {
				_ = p.DeleteATProtoSession(accountID)
			}
			continue
		}
		key, err := decodeDPoPKey(rec.DPoPKey)
		if err != nil {
			_ = p.DeleteATProtoSession(accountID)
			continue
		}
		a.mu.Lock()
		if _, exists := a.sessions[accountID]; exists {
			a.mu.Unlock()
			continue
		}
		sess := &pdsSession{
			AccountID:     accountID,
			DID:           rec.DID,
			Handle:        rec.Handle,
			PDS:           rec.PDS,
			AccessJWT:     rec.AccessToken,
			RefreshJWT:    rec.RefreshToken,
			AuthMethod:    "oauth",
			OAuth:         true,
			DPoPKey:       key,
			TokenEndpoint: rec.TokenEndpoint,
			OAuthClientID: rec.ClientID,
			Persisted:     true,
		}
		if rec.TokenExpiry != nil {
			sess.TokenExpiry = *rec.TokenExpiry
		}
		a.sessions[accountID] = sess
		a.mu.Unlock()
		restored++

		needsRefresh := sess.AccessJWT == "" || sess.TokenExpiry.IsZero() ||
			time.Now().Add(45*time.Second).After(sess.TokenExpiry)
		if !needsRefresh {
			continue
		}
		if err := a.refreshOAuthSession(ctx, sess); err != nil {
			if errors.Is(err, adapter.ErrUnauthorized) && ctx.Err() == nil {
				a.DeleteSession(accountID)
				restored--
				continue
			}
			errs = append(errs, fmt.Errorf("refresh %s: %w", accountID, err))
		}
	}
	return restored, errors.Join(errs...)
}

func (a *Adapter) persistActiveOAuthSessions() {
	a.mu.RLock()
	sessions := make([]*pdsSession, 0, len(a.sessions))
	for _, sess := range a.sessions {
		if sess != nil && sess.OAuth {
			sessions = append(sessions, sess)
		}
	}
	a.mu.RUnlock()
	for _, sess := range sessions {
		a.persistSession(sess)
	}
}

func (a *Adapter) persistSession(sess *pdsSession) {
	if sess == nil {
		return
	}
	a.persistMu.RLock()
	enabled := a.persistSessions
	p := a.persistence
	a.persistMu.RUnlock()
	if !enabled || p == nil {
		return
	}
	a.mu.RLock()
	if !sess.OAuth {
		a.mu.RUnlock()
		return
	}
	record, ok := sessionRecordLocked(sess)
	a.mu.RUnlock()
	if !ok {
		return
	}
	if err := p.SaveATProtoSession(record); err != nil {
		return
	}
	a.mu.Lock()
	if current := a.sessions[sess.AccountID]; current == sess {
		sess.Persisted = true
	}
	a.mu.Unlock()
}

func (a *Adapter) deletePersistedRecord(accountID string) {
	accountID = strings.TrimSpace(accountID)
	if accountID == "" {
		return
	}
	a.persistMu.RLock()
	p := a.persistence
	a.persistMu.RUnlock()
	if p == nil {
		return
	}
	_ = p.DeleteATProtoSession(accountID)
}

func sessionRecordLocked(sess *pdsSession) (*model.ATProtoSession, bool) {
	key, err := encodeDPoPKey(sess.DPoPKey)
	if err != nil {
		return nil, false
	}
	rec := &model.ATProtoSession{
		AccountID:     sess.AccountID,
		DID:           sess.DID,
		Handle:        sess.Handle,
		PDS:           sess.PDS,
		AccessToken:   sess.AccessJWT,
		RefreshToken:  sess.RefreshJWT,
		TokenEndpoint: sess.TokenEndpoint,
		ClientID:      sess.OAuthClientID,
		DPoPKey:       key,
		UpdatedAt:     time.Now().UTC(),
	}
	if !sess.TokenExpiry.IsZero() {
		t := sess.TokenExpiry
		rec.TokenExpiry = &t
	}
	return rec, true
}

func encodeDPoPKey(key *ecdsa.PrivateKey) (string, error) {
	if key == nil || key.D == nil {
		return "", fmt.Errorf("atproto: missing DPoP private key")
	}
	raw := key.D.FillBytes(make([]byte, 32))
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func decodeDPoPKey(raw string) (*ecdsa.PrivateKey, error) {
	data, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil || len(data) != 32 {
		return nil, fmt.Errorf("atproto: invalid persisted DPoP key")
	}
	curve := elliptic.P256()
	d := new(big.Int).SetBytes(data)
	if d.Sign() <= 0 || d.Cmp(curve.Params().N) >= 0 {
		return nil, fmt.Errorf("atproto: persisted DPoP key out of range")
	}
	x, y := curve.ScalarBaseMult(data)
	return &ecdsa.PrivateKey{
		PublicKey: ecdsa.PublicKey{Curve: curve, X: x, Y: y},
		D:         d,
	}, nil
}
