package api

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	mediapkg "github.com/knotia-project/knotia/server/media"
	"github.com/knotia-project/knotia/server/model"
)

const (
	maxMediaBytes        = 25 << 20 // 25 MiB per uploaded file
	maxMultipartOverhead = 1 << 20
)

// Supported media content types mapped to their storage extension.
var mediaExtensions = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/gif":  ".gif",
	"image/webp": ".webp",
	"video/mp4":  ".mp4",
	"video/webm": ".webm",
	"audio/mpeg": ".mp3",
}

func mediaKey(media *model.Media) string {
	ext := mediaExtensions[media.ContentType]
	if ext == "" {
		ext = ".bin"
	}
	return media.ID + ext
}

// handleUploadMedia accepts a multipart upload (field "file"), validates it as
// a supported media type, stores it via the configured media backend and
// returns its metadata and URL.
func (s *Server) handleUploadMedia(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	if s.mediaStorage == nil {
		s.writeError(w, newAPIError(http.StatusNotImplemented, "not_implemented", "media uploads are disabled"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxMediaBytes+maxMultipartOverhead)
	if err := r.ParseMultipartForm(maxMediaBytes); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			s.writeError(w, newAPIError(http.StatusRequestEntityTooLarge, "payload_too_large", "file exceeds 25 MiB limit"))
			return
		}
		s.writeError(w, newInvalidInput(fmt.Sprintf("invalid multipart upload: %v", err)))
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		s.writeError(w, newAPIError(http.StatusBadRequest, "invalid_input", "multipart field \"file\" is required"))
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, maxMediaBytes+1))
	if err != nil {
		s.writeError(w, newAPIError(http.StatusBadRequest, "invalid_input", "failed to read uploaded file"))
		return
	}
	if len(data) == 0 {
		s.writeError(w, newAPIError(http.StatusBadRequest, "invalid_input", "uploaded file is empty"))
		return
	}
	if len(data) > maxMediaBytes {
		s.writeError(w, newAPIError(http.StatusRequestEntityTooLarge, "payload_too_large", "file exceeds 25 MiB limit"))
		return
	}
	contentType := http.DetectContentType(data)
	if semi := strings.IndexByte(contentType, ';'); semi >= 0 {
		contentType = strings.TrimSpace(contentType[:semi])
	}
	if _, allowed := mediaExtensions[contentType]; !allowed {
		s.writeError(w, newAPIError(http.StatusUnsupportedMediaType, "unsupported_media_type", "only JPEG, PNG, GIF, WebP images, MP4, WebM video or MP3 audio are supported"))
		return
	}

	id := model.RandomToken(16)
	filename := ""
	if header != nil {
		filename = filepath.Base(strings.TrimSpace(header.Filename))
		if filename == "." || filename == string(filepath.Separator) {
			filename = ""
		}
	}
	width, height := 0, 0
	if strings.HasPrefix(contentType, "image/") {
		width, height = mediapkg.ProbeImageDimensions(contentType, data)
	}
	media := &model.Media{
		ID:          id,
		AccountID:   current.ID,
		Filename:    filename,
		ContentType: contentType,
		Size:        int64(len(data)),
		Width:       width,
		Height:      height,
		Storage:     s.mediaStorage.Name(),
		CreatedAt:   s.clock().UTC(),
	}
	if err := s.mediaStorage.Put(r.Context(), mediaKey(media), data, contentType); err != nil {
		s.writeError(w, fmt.Errorf("store media file: %w", err))
		return
	}
	if err := s.store.AddMedia(media); err != nil {
		_ = s.mediaStorage.Delete(r.Context(), mediaKey(media))
		s.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"media": media,
		"url":   media.URL(),
	})
}

type mediaListItem struct {
	model.Media
	URL string `json:"url"`
}

// handleListOwnMedia lists media uploaded by the authenticated account.
func (s *Server) handleListOwnMedia(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	items := make([]mediaListItem, 0)
	for _, m := range s.store.ListMedia(current.ID) {
		items = append(items, mediaListItem{Media: m, URL: m.URL()})
	}
	storage := ""
	if s.mediaStorage != nil {
		storage = s.mediaStorage.Name()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"media":   items,
		"count":   len(items),
		"storage": storage,
	})
}

// handleGetMedia serves an uploaded media file publicly.
func (s *Server) handleGetMedia(w http.ResponseWriter, r *http.Request) {
	media, err := s.store.GetMedia(r.PathValue("id"))
	if err != nil {
		s.writeError(w, err)
		return
	}
	if s.mediaStorage == nil {
		s.writeError(w, interopNotFound())
		return
	}
	data, err := s.mediaStorage.Get(r.Context(), mediaKey(media))
	if err != nil {
		s.writeError(w, interopNotFound())
		return
	}
	w.Header().Set("Content-Type", media.ContentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("ETag", `"`+media.ID+`"`)
	http.ServeContent(w, r, media.ID, media.CreatedAt, bytes.NewReader(data))
}

// handleDeleteMedia removes an uploaded media object owned by the caller.
func (s *Server) handleDeleteMedia(w http.ResponseWriter, r *http.Request) {
	current, ok := s.requireAccount(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	media, err := s.store.GetMedia(id)
	if err != nil {
		s.writeError(w, err)
		return
	}
	if media.AccountID != current.ID {
		s.writeError(w, interopForbidden())
		return
	}
	if err := s.store.DeleteMedia(id, current.ID); err != nil {
		s.writeError(w, err)
		return
	}
	if s.mediaStorage != nil {
		_ = s.mediaStorage.Delete(r.Context(), mediaKey(media))
	}
	w.WriteHeader(http.StatusNoContent)
}
