package media

import (
	"bytes"
	"path/filepath"
	"strings"
)

var imageExts = map[string]string{
	"jpg": "image/jpeg", "jpeg": "image/jpeg", "jpe": "image/jpeg", "png": "image/png", "gif": "image/gif", "webp": "image/webp",
	"tif": "image/tiff", "tiff": "image/tiff", "bmp": "image/bmp", "heic": "image/heic", "heif": "image/heif", "avif": "image/avif",
	"jfif": "image/jpeg",
}

var videoExts = map[string]string{
	"mp4": "video/mp4", "m4v": "video/mp4", "mov": "video/quicktime", "mkv": "video/x-matroska", "webm": "video/webm", "avi": "video/x-msvideo",
	"wmv": "video/x-ms-wmv", "flv": "video/x-flv", "mpg": "video/mpeg", "mpeg": "video/mpeg", "mts": "video/mp2t", "m2ts": "video/mp2t",
	"ts": "video/mp2t", "3gp": "video/3gpp", "3g2": "video/3gpp2", "ogv": "video/ogg", "mxf": "application/mxf", "vob": "video/mpeg",
}

// Ext returns the lower-case extension without dot.
func Ext(name string) string {
	return strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
}

// Classify returns "image"/"video" for allowed extensions.
func Classify(name string) (kind string, ok bool) {
	e := Ext(name)
	if _, ok := imageExts[e]; ok {
		return "image", true
	}
	if _, ok := rawExts[e]; ok {
		return "image", true
	}
	if _, ok := videoExts[e]; ok {
		return "video", true
	}
	return "", false
}

func IsRaw(ext string) bool { _, ok := rawExts[ext]; return ok }

func MimeFor(ext string) string {
	if m, ok := imageExts[ext]; ok {
		return m
	}
	if m, ok := rawExts[ext]; ok {
		return m
	}
	if m, ok := videoExts[ext]; ok {
		return m
	}
	return "application/octet-stream"
}

// SniffBad rejects content that is obviously not media (scripts, executables, markup).
func SniffBad(head []byte) bool {
	h := bytes.TrimLeft(head, " \t\r\n\xef\xbb\xbf")
	for _, p := range []string{"<", "#!", "MZ", "\x7fELF", "PK\x03\x04", "%PDF", "{"} {
		if bytes.HasPrefix(h, []byte(p)) {
			return true
		}
	}
	return false
}

// SafeName produces a display-safe file name.
func SafeName(n string) string {
	n = filepath.Base(strings.ReplaceAll(n, "\\", "/"))
	n = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, n)
	n = strings.TrimSpace(n)
	if n == "" || n == "." || n == ".." {
		n = "upload"
	}
	if len(n) > 200 {
		ext := filepath.Ext(n)
		n = n[:200-len(ext)] + ext
	}
	return n
}
