package media_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/knotia-project/knotia/server/media"
)

func TestLocalStorageRoundTrip(t *testing.T) {
	st := media.NewLocal(t.TempDir())
	ctx := context.Background()
	if err := st.Put(ctx, "abc.png", []byte("payload"), "image/png"); err != nil {
		t.Fatalf("Put: %v", err)
	}
	got, err := st.Get(ctx, "abc.png")
	if err != nil || string(got) != "payload" {
		t.Fatalf("Get = %q err=%v", got, err)
	}
	if err := st.Delete(ctx, "abc.png"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := st.Get(ctx, "abc.png"); err == nil {
		t.Errorf("Get after delete should fail")
	}
	// Path traversal keys are rejected.
	if err := st.Put(ctx, "../escape", []byte("x"), "text/plain"); err == nil {
		t.Errorf("unsafe key accepted")
	}
}

func TestS3StorageRequestsAndSigning(t *testing.T) {
	var mu sync.Mutex
	objects := make(map[string][]byte)
	var lastAuth, lastPath, lastContentType string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		lastAuth = r.Header.Get("Authorization")
		lastPath = r.URL.Path
		lastContentType = r.Header.Get("Content-Type")
		if !strings.HasPrefix(lastAuth, "AWS4-HMAC-SHA256 Credential=AKIA/") {
			http.Error(w, "missing sigv4", http.StatusForbidden)
			return
		}
		switch r.Method {
		case http.MethodPut:
			data, _ := io.ReadAll(r.Body)
			objects[r.URL.Path] = data
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			data, ok := objects[r.URL.Path]
			if !ok {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(data)
		case http.MethodDelete:
			delete(objects, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, "unexpected method", http.StatusMethodNotAllowed)
		}
	}))
	defer srv.Close()

	st, err := media.NewS3(media.S3Config{
		Endpoint: srv.URL, Bucket: "knotia-media", AccessKey: "AKIA", SecretKey: "secret",
		Region: "us-east-1", Prefix: "uploads/", HTTPClient: srv.Client(),
		Clock: func() time.Time { return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("NewS3: %v", err)
	}
	ctx := context.Background()
	if err := st.Put(ctx, "abc.png", []byte("image-bytes"), "image/png"); err != nil {
		t.Fatalf("S3 Put: %v", err)
	}
	mu.Lock()
	if lastPath != "/knotia-media/uploads/abc.png" {
		t.Errorf("PUT path = %q", lastPath)
	}
	if lastContentType != "image/png" {
		t.Errorf("Content-Type = %q", lastContentType)
	}
	mu.Unlock()
	got, err := st.Get(ctx, "abc.png")
	if err != nil || string(got) != "image-bytes" {
		t.Fatalf("S3 Get = %q err=%v", got, err)
	}
	if err := st.Delete(ctx, "abc.png"); err != nil {
		t.Fatalf("S3 Delete: %v", err)
	}
	if _, err := st.Get(ctx, "abc.png"); err == nil {
		t.Errorf("S3 Get after delete should fail")
	}
}

func TestProbeImageDimensions(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 40, 24))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	if w, h := media.ProbeImageDimensions("image/png", buf.Bytes()); w != 40 || h != 24 {
		t.Errorf("PNG dimensions = %dx%d, want 40x24", w, h)
	}

	// Minimal VP8X WebP header carrying a 300x200 canvas.
	webp := make([]byte, 30)
	copy(webp[0:4], "RIFF")
	binary.LittleEndian.PutUint32(webp[4:8], 22)
	copy(webp[8:12], "WEBP")
	copy(webp[12:16], "VP8X")
	binary.LittleEndian.PutUint32(webp[16:20], 10)
	// payload starts at offset 20: flags at 20, reserved 21-23, width-1 at 24-26, height-1 at 27-29
	webp[24] = byte(299 & 0xff)
	webp[25] = byte((299 >> 8) & 0xff)
	webp[26] = byte((299 >> 16) & 0xff)
	webp[27] = byte(199 & 0xff)
	webp[28] = byte((199 >> 8) & 0xff)
	webp[29] = byte((199 >> 16) & 0xff)
	if w, h := media.ProbeImageDimensions("image/webp", webp); w != 300 || h != 200 {
		t.Errorf("WebP dimensions = %dx%d, want 300x200", w, h)
	}
	if w, h := media.ProbeImageDimensions("image/png", []byte("not an image")); w != 0 || h != 0 {
		t.Errorf("invalid image dimensions = %dx%d, want 0x0", w, h)
	}
}
