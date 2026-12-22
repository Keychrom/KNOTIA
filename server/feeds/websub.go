package feeds

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/knotia-project/knotia/server/model"
)

// WebSub errors.
var (
	ErrWebSubNotFound     = errors.New("feeds: websub subscription not found")
	ErrWebSubUnauthorized = errors.New("feeds: invalid websub signature")
	ErrWebSubInvalid      = errors.New("feeds: invalid websub request")
)

const websubLeaseSeconds = 86400

// SetInstanceURL sets the public base URL used to build WebSub callback URLs.
func (s *Service) SetInstanceURL(raw string) {
	s.instanceURL.Store(strings.TrimRight(strings.TrimSpace(raw), "/"))
}

func (s *Service) getInstanceURL() string {
	v, _ := s.instanceURL.Load().(string)
	return v
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand failure is practically unrecoverable; fall back to time.
		for i := range b {
			b[i] = byte(time.Now().UnixNano() >> (i % 8))
		}
	}
	return hex.EncodeToString(b)
}

func generateWebSubSecret() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Service) webSubCallbackURL(token string) string {
	base := s.getInstanceURL()
	if base == "" {
		return ""
	}
	return base + "/api/v1/feeds/websub/callback/" + token
}

func (s *Service) syncWebSub(ctx context.Context, feed *model.Feed, parsed *Parsed) {
	if parsed == nil {
		return
	}
	hubURL := strings.TrimSpace(parsed.HubURL)
	topic := strings.TrimSpace(parsed.FeedURL)
	if topic == "" {
		topic = feed.URL
	}
	existing := s.store.GetWebSubSubscription(feed.ID)
	if hubURL == "" {
		if existing != nil {
			s.store.DeleteWebSubSubscription(feed.ID)
		}
		if feed.HubURL != "" || feed.WebSubActive {
			feed.HubURL = ""
			feed.WebSubActive = false
			_ = s.store.SaveFeed(feed)
		}
		return
	}
	if existing != nil && existing.HubURL == hubURL && existing.Topic == topic {
		if existing.Verified {
			if feed.HubURL != hubURL || !feed.WebSubActive {
				feed.HubURL = hubURL
				feed.WebSubActive = true
				_ = s.store.SaveFeed(feed)
			}
			return
		}
		// Verification failed or never completed; retry the subscription.
		_ = s.sendWebSubSubscribe(ctx, existing)
		if latest := s.store.GetWebSubSubscription(feed.ID); latest != nil {
			feed.HubURL = latest.HubURL
			feed.WebSubActive = latest.Verified
			_ = s.store.SaveFeed(feed)
		}
		return
	}
	if existing != nil {
		_ = s.sendWebSubUnsubscribe(ctx, existing)
	}
	now := s.clock().UTC()
	sub := &model.WebSubSubscription{
		FeedID:        feed.ID,
		AccountID:     feed.AccountID,
		HubURL:        hubURL,
		Topic:         topic,
		CallbackToken: randomHex(24),
		Secret:        generateWebSubSecret(),
		SubscribedAt:  now,
	}
	if err := s.store.SaveWebSubSubscription(sub); err != nil {
		s.logger.Warn("websub save subscription failed", "feed", feed.ID, "err", err)
		return
	}
	feed.HubURL = hubURL
	feed.WebSubActive = false
	_ = s.store.SaveFeed(feed)
	if err := s.sendWebSubSubscribe(ctx, sub); err != nil {
		s.logger.Debug("websub subscribe failed", "feed", feed.URL, "hub", hubURL, "err", err)
	}
	if latest := s.store.GetWebSubSubscription(feed.ID); latest != nil {
		feed.HubURL = latest.HubURL
		feed.WebSubActive = latest.Verified
		_ = s.store.SaveFeed(feed)
	}
}

func (s *Service) sendWebSubSubscribe(ctx context.Context, sub *model.WebSubSubscription) error {
	callback := s.webSubCallbackURL(sub.CallbackToken)
	if callback == "" {
		sub.LastError = "instance URL is not configured for WebSub callbacks"
		_ = s.store.SaveWebSubSubscription(sub)
		return errors.New(sub.LastError)
	}
	form := url.Values{
		"hub.mode":          {"subscribe"},
		"hub.topic":         {sub.Topic},
		"hub.callback":      {callback},
		"hub.verify":        {"sync"},
		"hub.secret":        {sub.Secret},
		"hub.lease_seconds": {fmt.Sprintf("%d", websubLeaseSeconds)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.HubURL, strings.NewReader(form.Encode()))
	if err != nil {
		sub.LastError = truncate(err.Error(), lastErrorMaxLength)
		_ = s.store.SaveWebSubSubscription(sub)
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", userAgent)
	resp, err := s.client.Do(req)
	if err != nil {
		sub.LastError = truncate(err.Error(), lastErrorMaxLength)
		_ = s.store.SaveWebSubSubscription(sub)
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	// Reload: the hub may have verified our callback synchronously already.
	latest := s.store.GetWebSubSubscription(sub.FeedID)
	if latest == nil {
		latest = sub
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		latest.LastError = fmt.Sprintf("hub returned HTTP %d", resp.StatusCode)
		_ = s.store.SaveWebSubSubscription(latest)
		return errors.New(latest.LastError)
	}
	latest.LastError = ""
	_ = s.store.SaveWebSubSubscription(latest)
	return nil
}

func (s *Service) sendWebSubUnsubscribe(ctx context.Context, sub *model.WebSubSubscription) error {
	callback := s.webSubCallbackURL(sub.CallbackToken)
	if callback == "" {
		return nil
	}
	form := url.Values{
		"hub.mode":     {"unsubscribe"},
		"hub.topic":    {sub.Topic},
		"hub.callback": {callback},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.HubURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", userAgent)
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return nil
}

// UnsubscribeWebSub sends a best-effort unsubscribe to the hub and removes the
// stored subscription. It is called when a feed subscription is deleted.
func (s *Service) UnsubscribeWebSub(ctx context.Context, feedID string) {
	sub := s.store.GetWebSubSubscription(feedID)
	if sub != nil {
		_ = s.sendWebSubUnsubscribe(ctx, sub)
	}
	s.store.DeleteWebSubSubscription(feedID)
}

// VerifyWebSub handles a hub verification request (subscribe or unsubscribe).
// It returns nil when the challenge should be echoed to the hub.
func (s *Service) VerifyWebSub(token, mode, topic, challenge string) error {
	sub := s.store.FindWebSubSubscriptionByToken(token)
	if sub == nil {
		return ErrWebSubNotFound
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != "subscribe" && mode != "unsubscribe" {
		return fmt.Errorf("%w: unsupported hub.mode %q", ErrWebSubInvalid, mode)
	}
	if topic != "" && topic != sub.Topic {
		return fmt.Errorf("%w: hub.topic does not match subscription", ErrWebSubInvalid)
	}
	now := s.clock().UTC()
	feed, _ := s.store.GetFeed(sub.FeedID)
	if mode == "subscribe" {
		sub.Verified = true
		sub.VerifiedAt = &now
		sub.LastError = ""
		expires := now.Add(websubLeaseSeconds * time.Second)
		sub.ExpiresAt = &expires
		if err := s.store.SaveWebSubSubscription(sub); err != nil {
			return err
		}
		if feed != nil {
			feed.HubURL = sub.HubURL
			feed.WebSubActive = true
			_ = s.store.SaveFeed(feed)
		}
		return nil
	}
	sub.Verified = false
	sub.LastError = ""
	if err := s.store.SaveWebSubSubscription(sub); err != nil {
		return err
	}
	if feed != nil {
		feed.WebSubActive = false
		_ = s.store.SaveFeed(feed)
	}
	return nil
}

// HandleWebSubPush verifies a signed content distribution request and ingests
// the pushed feed document directly (without an extra GET).
func (s *Service) HandleWebSubPush(token, signature string, body []byte) error {
	sub := s.store.FindWebSubSubscriptionByToken(token)
	if sub == nil {
		return ErrWebSubNotFound
	}
	sig := strings.TrimSpace(signature)
	if strings.HasPrefix(strings.ToLower(sig), "sha256=") {
		sig = sig[len("sha256="):]
	}
	provided, err := hex.DecodeString(strings.TrimSpace(sig))
	if err != nil || len(provided) == 0 {
		return ErrWebSubUnauthorized
	}
	mac := hmac.New(sha256.New, []byte(sub.Secret))
	_, _ = mac.Write(body)
	if !hmac.Equal(provided, mac.Sum(nil)) {
		return ErrWebSubUnauthorized
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	feed, err := s.store.GetFeed(sub.FeedID)
	if err != nil {
		return ErrWebSubNotFound
	}
	parsed, err := Parse(body, sub.Topic)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrWebSubInvalid, err)
	}
	now := s.clock().UTC()
	if parsed.Title != "" {
		feed.Title = parsed.Title
	}
	if parsed.SiteURL != "" {
		feed.SiteURL = parsed.SiteURL
	}
	feed.Protocol = parsed.Protocol
	feed.LastFetchedAt = &now
	feed.LastSuccessAt = &now
	feed.LastStatus = "ok"
	feed.LastError = ""
	feed.WebSubActive = true
	if _, err := s.ingest(feed, parsed.Items); err != nil {
		s.logger.Warn("websub ingest failed", "feed", feed.ID, "err", err)
	}
	if err := s.store.SaveFeed(feed); err != nil {
		return err
	}
	sub.Verified = true
	if sub.VerifiedAt == nil {
		sub.VerifiedAt = &now
	}
	sub.LastPushAt = &now
	sub.LastError = ""
	_ = s.store.SaveWebSubSubscription(sub)
	return nil
}
