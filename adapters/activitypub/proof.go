package activitypub

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
)

var _ adapter.ProofVerifier = (*Adapter)(nil)

// VerifyOwnership verifies ownership of an ActivityPub account using the
// "http-get" proof method: the actor document fetched from the claimed
// identity must contain the challenge string (16+ characters) in a profile
// field such as name, summary or attachment.
func (a *Adapter) VerifyOwnership(ctx context.Context, identifier string, proof model.Proof) error {
	if proof.Method != "http-get" {
		return fmt.Errorf("activitypub: unsupported proof method %q", proof.Method)
	}
	challenge := strings.TrimSpace(proof.Challenge)
	if len(challenge) < 16 {
		return fmt.Errorf("activitypub: challenge must be at least 16 characters")
	}
	profile, err := a.FetchProfile(ctx, identifier)
	if err != nil {
		return fmt.Errorf("activitypub: fetch profile for proof: %w", err)
	}
	if len(profile.Raw) == 0 {
		return fmt.Errorf("activitypub: actor document has no raw payload")
	}
	var doc any
	if err := json.Unmarshal(profile.Raw, &doc); err != nil {
		return fmt.Errorf("activitypub: decode actor for proof: %w", err)
	}
	if !jsonContainsString(doc, challenge) {
		return fmt.Errorf("activitypub: challenge not found in actor profile")
	}
	return nil
}

func jsonContainsString(v any, want string) bool {
	switch x := v.(type) {
	case string:
		return strings.Contains(x, want)
	case []any:
		for _, item := range x {
			if jsonContainsString(item, want) {
				return true
			}
		}
	case map[string]any:
		for _, item := range x {
			if jsonContainsString(item, want) {
				return true
			}
		}
	}
	return false
}
