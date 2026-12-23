package atproto

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/knotia-project/knotia/server/adapter"
	"github.com/knotia-project/knotia/server/model"
)

const (
	maxEmbedImages   = 4
	maxEmbedImageLen = 2_000_000 // AT Protocol image blob limit (2 MB)
	maxEmbedAltChars = 2000
)

// AttachmentLoader resolves a KNOTIA media URL (for example /media/{id}) to
// raw bytes and a MIME content type.
type AttachmentLoader func(ctx context.Context, rawURL string) (data []byte, contentType string, err error)

// SetAttachmentLoader configures how local /media/ URLs are read for AT
// Protocol image uploads (uploadBlob).
func (a *Adapter) SetAttachmentLoader(loader AttachmentLoader) {
	a.mediaMu.Lock()
	a.attachmentLoader = loader
	a.mediaMu.Unlock()
}

func normalizeMediaType(ct string) string {
	ct = strings.TrimSpace(strings.ToLower(ct))
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = strings.TrimSpace(ct[:i])
	}
	return ct
}

func isSupportedImageType(ct string) bool {
	switch ct {
	case "image/jpeg", "image/png", "image/webp", "image/gif":
		return true
	default:
		return false
	}
}

func (a *Adapter) uploadImages(ctx context.Context, sess *pdsSession, attachments []model.Attachment) ([]map[string]any, error) {
	if len(attachments) == 0 {
		return nil, nil
	}
	if len(attachments) > maxEmbedImages {
		return nil, fmt.Errorf("%w: AT Protocol supports at most %d images per post", adapter.ErrInvalidInput, maxEmbedImages)
	}
	a.mediaMu.RLock()
	loader := a.attachmentLoader
	a.mediaMu.RUnlock()
	if loader == nil {
		return nil, fmt.Errorf("atproto: image attachments require a configured media loader")
	}
	images := make([]map[string]any, 0, len(attachments))
	for _, att := range attachments {
		rawURL := strings.TrimSpace(att.URL)
		if !strings.HasPrefix(rawURL, "/media/") {
			return nil, fmt.Errorf("%w: AT Protocol images must be uploaded KNOTIA media (/media/...)", adapter.ErrInvalidInput)
		}
		data, contentType, err := loader(ctx, rawURL)
		if err != nil {
			return nil, fmt.Errorf("atproto: load attachment %s: %w", rawURL, err)
		}
		contentType = normalizeMediaType(contentType)
		if contentType == "" {
			contentType = normalizeMediaType(att.MediaType)
		}
		if !isSupportedImageType(contentType) {
			return nil, &adapter.CapabilityError{
				Protocol:   model.ProtocolATProto,
				Capability: adapter.CapPublish,
				Reason:     "AT Protocol supports JPEG, PNG, WebP and GIF images only",
			}
		}
		if len(data) == 0 {
			return nil, fmt.Errorf("%w: image attachment is empty", adapter.ErrInvalidInput)
		}
		if len(data) > maxEmbedImageLen {
			return nil, fmt.Errorf("%w: image exceeds the 2 MB AT Protocol limit", adapter.ErrInvalidInput)
		}
		alt := strings.TrimSpace(att.Description)
		if runes := []rune(alt); len(runes) > maxEmbedAltChars {
			alt = string(runes[:maxEmbedAltChars])
		}
		blob, err := a.uploadBlob(ctx, sess, data, contentType)
		if err != nil {
			return nil, err
		}
		image := map[string]any{
			"alt":   alt,
			"image": blob,
		}
		if att.Width > 0 && att.Height > 0 {
			image["aspectRatio"] = map[string]int{"width": att.Width, "height": att.Height}
		}
		images = append(images, image)
	}
	return images, nil
}

func (a *Adapter) uploadBlob(ctx context.Context, sess *pdsSession, data []byte, contentType string) (json.RawMessage, error) {
	response, err := a.pdsRequest(ctx, sess, http.MethodPost, "/xrpc/com.atproto.repo.uploadBlob",
		rawHTTPBody{Data: data, ContentType: contentType})
	if err != nil {
		return nil, err
	}
	var out struct {
		Blob json.RawMessage `json:"blob"`
	}
	if err := json.Unmarshal(response, &out); err != nil {
		return nil, fmt.Errorf("atproto: decode uploadBlob response: %w", err)
	}
	if len(out.Blob) == 0 || strings.TrimSpace(string(out.Blob)) == "null" {
		return nil, fmt.Errorf("atproto: uploadBlob response did not include a blob")
	}
	return out.Blob, nil
}

func buildPostEmbed(images []map[string]any, quote map[string]string) map[string]any {
	switch {
	case len(images) > 0 && quote != nil:
		return map[string]any{
			"$type": "app.bsky.embed.recordWithMedia",
			"record": map[string]any{
				"$type":  "app.bsky.embed.record",
				"record": quote,
			},
			"media": map[string]any{
				"$type":  "app.bsky.embed.images",
				"images": images,
			},
		}
	case len(images) > 0:
		return map[string]any{
			"$type":  "app.bsky.embed.images",
			"images": images,
		}
	case quote != nil:
		return map[string]any{
			"$type":  "app.bsky.embed.record",
			"record": quote,
		}
	default:
		return nil
	}
}
