package interop

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
)

// IdentityResolver parses identifiers across protocols and resolves remote
// profiles through the matching adapter.
type IdentityResolver struct {
	registry    *adapter.Registry
	localDomain string
}

// NewIdentityResolver creates a resolver. localDomain is the instance domain
// (e.g. "social.example") used to recognize local handles.
func NewIdentityResolver(registry *adapter.Registry, localDomain string) *IdentityResolver {
	return &IdentityResolver{
		registry:    registry,
		localDomain: strings.ToLower(strings.TrimSpace(localDomain)),
	}
}

// ParsedIdentity is the result of parsing an identifier.
type ParsedIdentity struct {
	Protocol   model.Protocol `json:"protocol"`
	Identifier string         `json:"identifier"`
	Instance   string         `json:"instance,omitempty"`
	Handle     string         `json:"handle,omitempty"`
}

// Parse converts a raw identifier into a protocol-specific identity:
//
//	urn:knotia:user:…            → knotia
//	@user@host                   → knotia if host is the local domain, else activitypub
//	https://host/users/alice     → activitypub
//	npub1…                       → nostr
//	did:plc:…                    → atproto
//	atproto:user.bsky.social     → atproto (explicit prefix required for bare handles)
//	<protocol>:<identifier>      → explicit protocol
func (r *IdentityResolver) Parse(raw string) (ParsedIdentity, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ParsedIdentity{}, fmt.Errorf("%w: empty identifier", ErrInvalidInput)
	}

	// Explicit protocol prefix.
	low := strings.ToLower(s)
	for _, p := range []model.Protocol{
		model.ProtocolKnotia, model.ProtocolActivityPub, model.ProtocolNostr,
		model.ProtocolATProto, model.ProtocolConcrnt, model.ProtocolMatrix,
		model.ProtocolRSS, model.ProtocolAtom,
	} {
		prefix := string(p) + ":"
		if strings.HasPrefix(low, prefix) {
			rest := strings.TrimSpace(s[len(prefix):])
			if rest == "" {
				return ParsedIdentity{}, fmt.Errorf("%w: missing identifier after %q", ErrInvalidInput, prefix)
			}
			return r.parseFor(p, rest)
		}
	}

	// Explicit protocol prefix for custom/plugin adapters registered in the
	// adapter registry (for example "custom:alice@example.org").
	if idx := strings.Index(s, ":"); idx > 0 && !strings.Contains(s[:idx], "/") {
		prefix := model.Protocol(strings.ToLower(s[:idx]))
		if _, ok := r.registry.Get(prefix); ok {
			rest := strings.TrimSpace(s[idx+1:])
			if rest == "" {
				return ParsedIdentity{}, fmt.Errorf("%w: missing identifier after %q", ErrInvalidInput, s[:idx+1])
			}
			return r.parseFor(prefix, rest)
		}
	}

	// acct: URI (WebFinger style).
	if len(low) > 5 && low[:5] == "acct:" {
		s = s[5:]
		low = strings.ToLower(s)
	}

	// KNOTIA URN.
	if strings.HasPrefix(low, "urn:knotia:") {
		return ParsedIdentity{Protocol: model.ProtocolKnotia, Identifier: s}, nil
	}

	// Nostr bech32 identifiers.
	if hasAnyPrefix(low, "npub1", "nprofile1", "note1", "nevent1", "naddr1") {
		return ParsedIdentity{Protocol: model.ProtocolNostr, Identifier: s}, nil
	}

	// AT Protocol DID.
	if strings.HasPrefix(low, "did:") {
		return ParsedIdentity{Protocol: model.ProtocolATProto, Identifier: s}, nil
	}

	// Concrnt CCKV/CCFS URIs and CCIDs.
	if strings.HasPrefix(low, "cckv://") || strings.HasPrefix(low, "ccfs://") ||
		(strings.HasPrefix(low, "con1") && len(s) >= 20) {
		return ParsedIdentity{Protocol: model.ProtocolConcrnt, Identifier: s}, nil
	}

	// URL form.
	if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") {
		u, err := url.Parse(s)
		if err != nil || u.Host == "" {
			return ParsedIdentity{}, fmt.Errorf("%w: invalid URL identifier", ErrInvalidInput)
		}
		host := strings.ToLower(u.Hostname())
		return ParsedIdentity{
			Protocol:   model.ProtocolActivityPub,
			Identifier: s,
			Instance:   host,
		}, nil
	}

	// Handle form: @user@host or user@host.
	if strings.Contains(s, "@") {
		handle := strings.TrimPrefix(s, "@")
		parts := strings.Split(handle, "@")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return ParsedIdentity{}, fmt.Errorf("%w: malformed handle %q", ErrInvalidInput, raw)
		}
		user := parts[0]
		host := strings.ToLower(parts[1])
		canonical := "@" + user + "@" + host
		if r.localDomain != "" && host == r.localDomain {
			return ParsedIdentity{
				Protocol:   model.ProtocolKnotia,
				Identifier: canonical,
				Instance:   host,
				Handle:     canonical,
			}, nil
		}
		return ParsedIdentity{
			Protocol:   model.ProtocolActivityPub,
			Identifier: canonical,
			Instance:   host,
			Handle:     canonical,
		}, nil
	}

	// Bare domain-like handle (e.g. user.bsky.social) is ambiguous; require a
	// protocol prefix such as "atproto:".
	if strings.Contains(s, ".") {
		return ParsedIdentity{}, fmt.Errorf("%w: ambiguous identifier %q; use a protocol prefix such as atproto:%s", ErrInvalidInput, raw, raw)
	}

	return ParsedIdentity{}, fmt.Errorf("%w: unrecognized identifier %q", ErrInvalidInput, raw)
}

func (r *IdentityResolver) parseFor(p model.Protocol, rest string) (ParsedIdentity, error) {
	switch p {
	case model.ProtocolKnotia:
		if strings.HasPrefix(strings.ToLower(rest), "urn:knotia:") {
			return ParsedIdentity{Protocol: p, Identifier: rest}, nil
		}
		handle := strings.TrimPrefix(rest, "@")
		parts := strings.Split(handle, "@")
		if len(parts) == 2 && parts[0] != "" && parts[1] != "" {
			canonical := "@" + parts[0] + "@" + strings.ToLower(parts[1])
			return ParsedIdentity{Protocol: p, Identifier: canonical, Handle: canonical, Instance: strings.ToLower(parts[1])}, nil
		}
		if rest != "" {
			return ParsedIdentity{Protocol: p, Identifier: rest}, nil
		}
		return ParsedIdentity{}, fmt.Errorf("%w: malformed knotia identifier", ErrInvalidInput)
	case model.ProtocolActivityPub:
		if strings.HasPrefix(strings.ToLower(rest), "http://") || strings.HasPrefix(strings.ToLower(rest), "https://") {
			u, err := url.Parse(rest)
			if err != nil || u.Host == "" {
				return ParsedIdentity{}, fmt.Errorf("%w: invalid activitypub URL", ErrInvalidInput)
			}
			host := strings.ToLower(u.Hostname())
			return ParsedIdentity{Protocol: p, Identifier: rest, Instance: host}, nil
		}
		handle := strings.TrimPrefix(rest, "@")
		parts := strings.Split(handle, "@")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return ParsedIdentity{}, fmt.Errorf("%w: malformed activitypub handle %q", ErrInvalidInput, rest)
		}
		host := strings.ToLower(parts[1])
		canonical := "@" + parts[0] + "@" + host
		return ParsedIdentity{Protocol: p, Identifier: canonical, Handle: canonical, Instance: host}, nil
	case model.ProtocolNostr:
		return ParsedIdentity{Protocol: p, Identifier: rest}, nil
	case model.ProtocolATProto:
		id := rest
		if !strings.HasPrefix(strings.ToLower(id), "did:") && !strings.HasPrefix(strings.ToLower(id), "at://") && !strings.HasPrefix(strings.ToLower(id), "https://") {
			id = strings.TrimPrefix(id, "@")
		}
		return ParsedIdentity{Protocol: p, Identifier: id}, nil
	case model.ProtocolConcrnt:
		id := rest
		if !strings.HasPrefix(strings.ToLower(id), "cckv://") && !strings.HasPrefix(strings.ToLower(id), "ccfs://") {
			id = strings.TrimPrefix(id, "@")
		}
		return ParsedIdentity{Protocol: p, Identifier: id}, nil
	default:
		return ParsedIdentity{Protocol: p, Identifier: rest}, nil
	}
}

// FetchProfile resolves a foreign identifier to a remote profile. Local
// identifiers return ErrLocal; local accounts are looked up in the store.
func (r *IdentityResolver) FetchProfile(ctx context.Context, raw string) (*adapter.RemoteProfile, error) {
	parsed, err := r.Parse(raw)
	if err != nil {
		return nil, err
	}
	if parsed.Protocol == model.ProtocolKnotia {
		return nil, fmt.Errorf("%w: %s", ErrLocal, raw)
	}
	a, ok := r.registry.Get(parsed.Protocol)
	if !ok {
		return nil, &CapabilityError{
			Protocol: parsed.Protocol,
			Reason:   "no adapter registered for this protocol",
		}
	}
	profile, err := a.FetchProfile(ctx, parsed.Identifier)
	if err != nil {
		return nil, err
	}
	if profile.Protocol == "" {
		profile.Protocol = parsed.Protocol
	}
	if profile.Instance == "" {
		profile.Instance = parsed.Instance
	}
	return profile, nil
}

func hasAnyPrefix(s string, prefixes ...string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}
