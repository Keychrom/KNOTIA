package main

import (
	"fmt"
	"strings"
	"time"

	mediapkg "github.com/knotia-project/knotia/server/media"
)

func boolString(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

func boolSetting(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func buildMediaStorage(get func(string) string) (mediapkg.Storage, error) {
	kind := strings.ToLower(strings.TrimSpace(get("media_storage")))
	if kind == "" {
		kind = "local"
	}
	if kind == "s3" {
		return mediapkg.NewS3(mediapkg.S3Config{
			Endpoint:  strings.TrimSpace(get("s3_endpoint")),
			Bucket:    strings.TrimSpace(get("s3_bucket")),
			AccessKey: strings.TrimSpace(get("s3_access_key")),
			SecretKey: strings.TrimSpace(get("s3_secret_key")),
			Region:    strings.TrimSpace(get("s3_region")),
			Prefix:    get("s3_prefix"),
		})
	}
	if kind != "local" {
		return nil, fmt.Errorf("unsupported media_storage %q (use local or s3)", kind)
	}
	dir := strings.TrimSpace(get("media_dir"))
	if dir == "" {
		return nil, nil
	}
	return mediapkg.NewLocal(dir), nil
}

func parseEditWindow(raw string) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("must be a Go duration (for example 24h)")
	}
	if d < 0 {
		return 0, fmt.Errorf("must not be negative")
	}
	return d, nil
}
