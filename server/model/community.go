package model

// CommunityInfo identifies a protocol community or topic timeline a post was
// published to (for example a Concrnt community timeline).
type CommunityInfo struct {
	URI         string   `json:"uri"`
	Protocol    Protocol `json:"protocol"`
	Name        string   `json:"name,omitempty"`
	Shortname   string   `json:"shortname,omitempty"`
	Description string   `json:"description,omitempty"`
	Banner      string   `json:"banner,omitempty"`
	Icon        string   `json:"icon,omitempty"`
	Server      string   `json:"server,omitempty"`
}
