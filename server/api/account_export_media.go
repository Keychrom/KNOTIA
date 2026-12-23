package api

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	mediapkg "github.com/knotia-project/knotia/server/media"
	"github.com/knotia-project/knotia/server/model"
)

const (
	maxImportedMedia           = 200
	maxArchiveAttachmentURLLen = 500
)

type accountExportMedia struct {
	ID              string    `json:"id"`
	Filename        string    `json:"filename,omitempty"`
	ContentType     string    `json:"content_type"`
	Size            int64     `json:"size"`
	Width           int       `json:"width,omitempty"`
	Height          int       `json:"height,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	DataBase64      string    `json:"data_base64,omitempty"`
	DataUnavailable bool      `json:"data_unavailable,omitempty"`
}

// exportAccountMedia returns metadata and base64 payloads for media owned by
// accountID. Files larger than the archive constraints are still reported but
// their payload may be omitted if storage is unavailable.
func (s *Server) exportAccountMedia(ctx context.Context, accountID string) []accountExportMedia {
	out := make([]accountExportMedia, 0)
	for _, media := range s.store.ListMedia(accountID) {
		item := accountExportMedia{
			ID:          media.ID,
			Filename:    media.Filename,
			ContentType: media.ContentType,
			Size:        media.Size,
			Width:       media.Width,
			Height:      media.Height,
			CreatedAt:   media.CreatedAt.UTC(),
		}
		if s.mediaStorage != nil {
			if data, err := s.mediaStorage.Get(ctx, mediaKey(&media)); err == nil && len(data) > 0 {
				item.DataBase64 = base64.StdEncoding.EncodeToString(data)
				item.Size = int64(len(data))
			} else {
				item.DataUnavailable = true
			}
		} else {
			item.DataUnavailable = true
		}
		out = append(out, item)
	}
	return out
}

// importAccountMedia restores media payloads into the current account's media
// library and returns a map of archive media IDs to newly created media IDs
// (used to rewrite local /media/ attachment URLs).
func (s *Server) importAccountMedia(ctx context.Context, accountID string, items []accountExportMedia, now time.Time, errs *[]string) (map[string]string, int, int) {
	mediaMap := make(map[string]string)
	imported := 0
	skipped := 0
	for i, item := range items {
		if strings.TrimSpace(item.DataBase64) == "" {
			*errs = append(*errs, fmt.Sprintf("media %s skipped: archive does not contain file data", mediaLabel(item, i)))
			skipped++
			continue
		}
		contentType := strings.TrimSpace(item.ContentType)
		if _, allowed := mediaExtensions[contentType]; !allowed {
			*errs = append(*errs, fmt.Sprintf("media %s skipped: unsupported content type %q", mediaLabel(item, i), contentType))
			skipped++
			continue
		}
		data, err := base64.StdEncoding.DecodeString(item.DataBase64)
		if err != nil || len(data) == 0 {
			*errs = append(*errs, fmt.Sprintf("media %s skipped: invalid base64 data", mediaLabel(item, i)))
			skipped++
			continue
		}
		if len(data) > maxMediaBytes {
			*errs = append(*errs, fmt.Sprintf("media %s skipped: file exceeds 25 MiB limit", mediaLabel(item, i)))
			skipped++
			continue
		}
		if s.mediaStorage == nil {
			*errs = append(*errs, fmt.Sprintf("media %s skipped: media storage is disabled", mediaLabel(item, i)))
			skipped++
			continue
		}
		// If the same archive media ID already exists under this account, reuse it.
		if item.ID != "" {
			if existing, err := s.store.GetMedia(item.ID); err == nil && existing.AccountID == accountID {
				mediaMap[item.ID] = existing.ID
				skipped++
				continue
			}
		}
		filename := filepath.Base(strings.TrimSpace(item.Filename))
		if filename == "." || filename == string(filepath.Separator) {
			filename = ""
		}
		width, height := item.Width, item.Height
		if strings.HasPrefix(contentType, "image/") {
			if w, h := mediapkg.ProbeImageDimensions(contentType, data); w > 0 && h > 0 {
				width, height = w, h
			}
		}
		createdAt := item.CreatedAt.UTC()
		if createdAt.IsZero() {
			createdAt = now
		}
		id := model.RandomToken(16)
		if item.ID != "" {
			// Deterministic ID per (account, archive media ID) keeps repeated
			// imports idempotent even when importing into another account.
			sum := sha256.Sum256([]byte(accountID + "|" + item.ID))
			id = hex.EncodeToString(sum[:16])
			if existing, err := s.store.GetMedia(id); err == nil && existing.AccountID == accountID {
				mediaMap[item.ID] = existing.ID
				skipped++
				continue
			}
		}
		media := &model.Media{
			ID:          id,
			AccountID:   accountID,
			Filename:    filename,
			ContentType: contentType,
			Size:        int64(len(data)),
			Width:       width,
			Height:      height,
			Storage:     s.mediaStorage.Name(),
			CreatedAt:   createdAt,
		}
		if err := s.mediaStorage.Put(ctx, mediaKey(media), data, contentType); err != nil {
			*errs = append(*errs, fmt.Sprintf("media %s: store file: %v", mediaLabel(item, i), err))
			skipped++
			continue
		}
		if err := s.store.AddMedia(media); err != nil {
			_ = s.mediaStorage.Delete(ctx, mediaKey(media))
			*errs = append(*errs, fmt.Sprintf("media %s: %v", mediaLabel(item, i), err))
			skipped++
			continue
		}
		if item.ID != "" {
			mediaMap[item.ID] = media.ID
		}
		imported++
	}
	return mediaMap, imported, skipped
}

func mediaLabel(item accountExportMedia, index int) string {
	if strings.TrimSpace(item.ID) != "" {
		return item.ID
	}
	return fmt.Sprintf("#%d", index)
}

// remapArchiveAttachment validates an attachment from an archive and rewrites
// local /media/{oldID} URLs to the newly imported media IDs when available.
func (s *Server) remapArchiveAttachment(att model.Attachment, mediaMap map[string]string) (model.Attachment, bool) {
	att.URL = strings.TrimSpace(att.URL)
	if att.URL == "" {
		return att, false
	}
	if strings.HasPrefix(att.URL, "/media/") {
		id := strings.TrimPrefix(att.URL, "/media/")
		if id == "" || strings.ContainsAny(id, "/\\?#") {
			return att, false
		}
		if mapped, ok := mediaMap[id]; ok {
			att.URL = "/media/" + mapped
			return att, true
		}
		if existing, err := s.store.GetMedia(id); err == nil {
			att.URL = "/media/" + existing.ID
			return att, true
		}
		return att, false
	}
	if len(att.URL) > maxArchiveAttachmentURLLen {
		return att, false
	}
	u, err := url.ParseRequestURI(att.URL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return att, false
	}
	return att, true
}
