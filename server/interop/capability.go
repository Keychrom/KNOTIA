// Package interop implements KNOTIA's interoperability layer: capability
// negotiation, identity resolution, object mapping and activity routing.
package interop

import (
	"context"
	"errors"
	"fmt"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
)

// Errors returned by the interoperability layer.
var (
	ErrInvalidInput = errors.New("interop: invalid input")
	ErrNotFound     = errors.New("interop: not found")
	ErrConflict     = errors.New("interop: conflict")
	ErrForbidden    = errors.New("interop: forbidden")
	ErrCapability   = errors.New("interop: capability not supported")
	ErrPrivacy      = errors.New("interop: visibility not representable by target protocol")
	ErrLocal        = errors.New("interop: identifier is local")
)

// CapabilityError describes why a capability or visibility request is refused.
type CapabilityError struct {
	Protocol   model.Protocol
	Capability adapter.Capability
	Visibility model.Visibility
	Reason     string
	Privacy    bool
}

func (e *CapabilityError) Error() string {
	if e.Capability == "" {
		return fmt.Sprintf("interop: %s: %s", e.Protocol, e.Reason)
	}
	return fmt.Sprintf("interop: %s cannot %s: %s", e.Protocol, e.Capability, e.Reason)
}

func (e *CapabilityError) Unwrap() error {
	if e.Privacy {
		return ErrPrivacy
	}
	return ErrCapability
}

// Decision is the result of a capability check.
type Decision struct {
	Allowed  bool
	Level    adapter.SupportLevel
	Reason   string
	Protocol model.Protocol
}

// CapabilityManager evaluates operations against adapter capability
// declarations and enforces the privacy rule (visibility is never widened).
type CapabilityManager struct {
	registry *adapter.Registry
}

// NewCapabilityManager creates a manager backed by the adapter registry.
func NewCapabilityManager(registry *adapter.Registry) *CapabilityManager {
	return &CapabilityManager{registry: registry}
}

// NativeCapabilities returns the capability set of the native KNOTIA protocol:
// every operation is fully supported and every visibility is representable.
func NativeCapabilities() adapter.CapabilitySet {
	supports := make(map[adapter.Capability]adapter.SupportLevel, len(adapter.AllCapabilities))
	for _, c := range adapter.AllCapabilities {
		supports[c] = adapter.SupportFull
	}
	return adapter.CapabilitySet{
		Protocol:    model.ProtocolKnotia,
		DisplayName: model.ProtocolKnotia.DisplayName(),
		Supports:    supports,
		Visibilities: []model.Visibility{
			model.VisibilityPublic, model.VisibilityUnlisted, model.VisibilityFollowers,
			model.VisibilityMentioned, model.VisibilityPrivate,
		},
	}
}

// Complete fills in every undeclared capability as unsupported so clients see
// a full matrix.
func Complete(set adapter.CapabilitySet) adapter.CapabilitySet {
	out := set
	if out.DisplayName == "" {
		out.DisplayName = out.Protocol.DisplayName()
	}
	supports := make(map[adapter.Capability]adapter.SupportLevel, len(adapter.AllCapabilities))
	for _, c := range adapter.AllCapabilities {
		if l := set.Level(c); l != "" {
			supports[c] = l
		} else {
			supports[c] = adapter.SupportUnsupported
		}
	}
	out.Supports = supports
	return out
}

// Capabilities returns the completed capability set for protocol p.
func (m *CapabilityManager) Capabilities(ctx context.Context, p model.Protocol) (adapter.CapabilitySet, error) {
	if p == model.ProtocolKnotia {
		return NativeCapabilities(), nil
	}
	a, ok := m.registry.Get(p)
	if !ok {
		return adapter.CapabilitySet{}, &CapabilityError{
			Protocol: p,
			Reason:   "no adapter registered for this protocol",
		}
	}
	set, err := a.Capabilities(ctx)
	if err != nil {
		return adapter.CapabilitySet{}, err
	}
	set.Protocol = p
	return Complete(set), nil
}

// Check decides whether protocol p can perform capability cap at visibility
// vis. An empty vis skips the visibility check.
func (m *CapabilityManager) Check(ctx context.Context, p model.Protocol, cap adapter.Capability, vis model.Visibility) (Decision, error) {
	set, err := m.Capabilities(ctx, p)
	if err != nil {
		var ce *CapabilityError
		if errors.As(err, &ce) {
			return Decision{Allowed: false, Level: adapter.SupportUnsupported, Reason: ce.Reason, Protocol: p}, nil
		}
		return Decision{}, err
	}
	level := set.Level(cap)
	if level == adapter.SupportUnsupported {
		reason := set.Notes[cap]
		if reason == "" {
			reason = "not supported by " + p.DisplayName()
		}
		return Decision{Allowed: false, Level: level, Reason: reason, Protocol: p}, nil
	}
	if vis != "" && !set.SupportsVisibility(vis) {
		return Decision{
			Allowed:  false,
			Level:    adapter.SupportUnsupported,
			Reason:   fmt.Sprintf("%s cannot represent %q visibility", p.DisplayName(), vis),
			Protocol: p,
		}, nil
	}
	return Decision{Allowed: true, Level: level, Reason: set.Notes[cap], Protocol: p}, nil
}

// Require returns nil when the operation is allowed, or a *CapabilityError
// with Privacy set when the refusal is due to visibility.
func (m *CapabilityManager) Require(ctx context.Context, p model.Protocol, cap adapter.Capability, vis model.Visibility) error {
	set, err := m.Capabilities(ctx, p)
	if err != nil {
		var ce *CapabilityError
		if errors.As(err, &ce) {
			return &CapabilityError{Protocol: p, Capability: cap, Visibility: vis, Reason: ce.Reason}
		}
		return err
	}
	if vis != "" && !set.SupportsVisibility(vis) {
		return &CapabilityError{
			Protocol:   p,
			Capability: cap,
			Visibility: vis,
			Reason:     fmt.Sprintf("%s cannot represent %q visibility; delivery refused to protect privacy", p.DisplayName(), vis),
			Privacy:    true,
		}
	}
	level := set.Level(cap)
	if level == adapter.SupportUnsupported {
		reason := set.Notes[cap]
		if reason == "" {
			reason = "not supported by " + p.DisplayName()
		}
		return &CapabilityError{Protocol: p, Capability: cap, Visibility: vis, Reason: reason}
	}
	return nil
}

// Matrix returns capability sets for the native protocol followed by every
// registered adapter, in registration order. Adapters whose capability
// declaration cannot be fetched (for example a temporarily unreachable
// external plugin) are skipped so a single degraded protocol does not break
// the whole capability matrix or web client bootstrap.
func (m *CapabilityManager) Matrix(ctx context.Context) ([]adapter.CapabilitySet, error) {
	out := []adapter.CapabilitySet{NativeCapabilities()}
	for _, p := range m.registry.Protocols() {
		set, err := m.Capabilities(ctx, p)
		if err != nil {
			continue
		}
		out = append(out, set)
	}
	return out, nil
}
