package model

// Visibility is the audience of a post. Values are ordered from broadest to
// narrowest; see Rank.
type Visibility string

const (
	VisibilityPublic    Visibility = "public"
	VisibilityUnlisted  Visibility = "unlisted"
	VisibilityFollowers Visibility = "followers"
	VisibilityMentioned Visibility = "mentioned"
	VisibilityPrivate   Visibility = "private"
)

// Valid reports whether v is a known visibility.
func (v Visibility) Valid() bool {
	switch v {
	case VisibilityPublic, VisibilityUnlisted, VisibilityFollowers,
		VisibilityMentioned, VisibilityPrivate:
		return true
	}
	return false
}

// Rank returns the restriction level. Higher means narrower audience.
func (v Visibility) Rank() int {
	switch v {
	case VisibilityPublic:
		return 0
	case VisibilityUnlisted:
		return 1
	case VisibilityFollowers:
		return 2
	case VisibilityMentioned:
		return 3
	case VisibilityPrivate:
		return 4
	default:
		return 99
	}
}

// NarrowerOrEqual reports whether v is at least as restrictive as other.
// Unknown visibilities are treated as maximally narrow.
func (v Visibility) NarrowerOrEqual(other Visibility) bool {
	return v.Rank() >= other.Rank()
}

// Narrower returns the more restrictive of a and b.
func Narrower(a, b Visibility) Visibility {
	if a.Rank() >= b.Rank() {
		return a
	}
	return b
}
