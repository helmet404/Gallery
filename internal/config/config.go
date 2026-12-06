// Package config loads runtime settings from environment variables.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

type Config struct {
	Addr          string // listen address, e.g. 127.0.0.1:4829
	DataDir       string // root for db + originals + derived + tmp
	AdminUser     string
	AdminPass     string
	SecureCookies bool

	MaxUploadBytes int64 // per request
	LightWorkers   int   // ingest (probe + thumbnails)
	VideoWorkers   int   // transcode + edit renders
	AIWorkers      int
	FFmpeg         string
	FFprobe        string
	Vips           string
	VipsHeader     string
	Exiftool       string
	DcrawEmu       string
	ThumbSize      int
	PreviewSize    int
	VideoCRF       int
	VideoPreset    string
	MaxWebHeight   int // transcodes are scaled down to this height

	AIURL           string // empty disables AI integration
	AIToken         string
	AIFaceThreshold float64

	AccelPrefix string // nginx X-Accel-Redirect prefix (e.g. /_protected); empty = serve from Go
	TrashDays   int
	WebDir      string // serve the frontend from disk instead of the embedded copy (development)
	SemanticMin float64
}

func env(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func envFloat(k string, def float64) float64 {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		if n, err := strconv.ParseFloat(v, 64); err == nil {
			return n
		}
	}
	return def
}

func envBool(k string, def bool) bool {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		switch strings.ToLower(v) {
		case "1", "true", "yes", "on":
			return true
		case "0", "false", "no", "off":
			return false
		}
	}
	return def
}

func Load() (*Config, error) {
	cpu := runtime.NumCPU()
	light := cpu
	if light < 2 {
		light = 2
	}
	if light > 8 {
		light = 8
	}
	c := &Config{
		Addr:            env("GALLERY_ADDR", "127.0.0.1:4829"),
		DataDir:         env("GALLERY_DATA", "./data"),
		AdminUser:       env("GALLERY_ADMIN_USER", "admin"),
		AdminPass:       os.Getenv("GALLERY_ADMIN_PASS"),
		SecureCookies:   envBool("GALLERY_SECURE_COOKIES", false),
		MaxUploadBytes:  int64(envFloat("GALLERY_MAX_UPLOAD_GB", 20) * (1 << 30)),
		LightWorkers:    envInt("GALLERY_WORKERS", light),
		VideoWorkers:    envInt("GALLERY_VIDEO_WORKERS", 1),
		AIWorkers:       envInt("GALLERY_AI_WORKERS", 1),
		FFmpeg:          env("GALLERY_FFMPEG", "ffmpeg"),
		FFprobe:         env("GALLERY_FFPROBE", "ffprobe"),
		Vips:            env("GALLERY_VIPS", "vips"),
		VipsHeader:      env("GALLERY_VIPSHEADER", "vipsheader"),
		Exiftool:        env("GALLERY_EXIFTOOL", "exiftool"),
		DcrawEmu:        env("GALLERY_DCRAW_EMU", "dcraw_emu"),
		ThumbSize:       envInt("GALLERY_THUMB_SIZE", 640),
		PreviewSize:     envInt("GALLERY_PREVIEW_SIZE", 2048),
		VideoCRF:        envInt("GALLERY_VIDEO_CRF", 23),
		VideoPreset:     env("GALLERY_VIDEO_PRESET", "veryfast"),
		MaxWebHeight:    envInt("GALLERY_MAX_WEB_HEIGHT", 1080),
		AIURL:           strings.TrimRight(os.Getenv("GALLERY_AI_URL"), "/"),
		AIToken:         os.Getenv("GALLERY_AI_TOKEN"),
		AIFaceThreshold: envFloat("GALLERY_FACE_THRESHOLD", 0.42),
		AccelPrefix:     strings.TrimRight(os.Getenv("GALLERY_ACCEL_PREFIX"), "/"),
		TrashDays:       envInt("GALLERY_TRASH_DAYS", 30),
		WebDir:          os.Getenv("GALLERY_WEB_DIR"),
		SemanticMin:     envFloat("GALLERY_SEMANTIC_MIN", 0.24),
	}
	abs, err := filepath.Abs(c.DataDir)
	if err != nil {
		return nil, fmt.Errorf("data dir: %w", err)
	}
	c.DataDir = abs
	return c, nil
}
