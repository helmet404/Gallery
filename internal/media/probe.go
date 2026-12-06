package media

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type VideoInfo struct {
	Width, Height  int
	Duration, FPS  float64
	VCodec, ACodec string
	PixFmt         string
	Container      string // ffprobe format_name
	Rotation       int
	HasAudio       bool
	HDR            bool
	Created        *time.Time // wall clock treated as UTC
	Lat, Lon       *float64
	ContentID      string
}

// Containers we are willing to hand to ffmpeg. This blocks demuxers such as
// hls/concat/sdp that can be abused to read local files or open network connections.
var allowedFormats = map[string]bool{
	"mov": true, "mp4": true, "m4a": true, "3gp": true, "3g2": true, "mj2": true,
	"matroska": true, "webm": true, "avi": true, "mpegts": true, "mpeg": true, "flv": true, "asf": true,
	"ogg": true, "gif": true, "mxf": true, "vob": true, "mpegvideo": true, "m4v": true,
	"image2": true, "png_pipe": true, "jpeg_pipe": true, "webp_pipe": true, "tiff_pipe": true, "bmp_pipe": true, "avif": true, "heif": true,
}

func formatAllowed(name string) bool {
	for _, n := range strings.Split(name, ",") {
		if allowedFormats[strings.TrimSpace(n)] {
			return true
		}
	}
	return false
}

type ffprobeOut struct {
	Streams []struct {
		CodecType     string `json:"codec_type"`
		CodecName     string `json:"codec_name"`
		Width         int    `json:"width"`
		Height        int    `json:"height"`
		PixFmt        string `json:"pix_fmt"`
		AvgFrameRate  string `json:"avg_frame_rate"`
		RFrameRate    string `json:"r_frame_rate"`
		Duration      string `json:"duration"`
		ColorTransfer string `json:"color_transfer"`
		Disposition   struct {
			AttachedPic int `json:"attached_pic"`
		} `json:"disposition"`
		Tags     map[string]string `json:"tags"`
		SideData []struct {
			Rotation float64 `json:"rotation"`
		} `json:"side_data_list"`
	} `json:"streams"`
	Format struct {
		FormatName string            `json:"format_name"`
		Duration   string            `json:"duration"`
		Tags       map[string]string `json:"tags"`
	} `json:"format"`
}

func parseRate(s string) float64 {
	parts := strings.Split(s, "/")
	if len(parts) == 2 {
		a, _ := strconv.ParseFloat(parts[0], 64)
		b, _ := strconv.ParseFloat(parts[1], 64)
		if b > 0 {
			return a / b
		}
	}
	f, _ := strconv.ParseFloat(s, 64)
	return f
}

func lowerKeys(m map[string]string) map[string]string {
	o := make(map[string]string, len(m))
	for k, v := range m {
		o[strings.ToLower(k)] = v
	}
	return o
}

var iso6709 = regexp.MustCompile(`^([+-]\d+(?:\.\d+)?)([+-]\d+(?:\.\d+)?)`)

func parseISO6709(s string) (lat, lon *float64) {
	m := iso6709.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return nil, nil
	}
	a, err1 := strconv.ParseFloat(m[1], 64)
	b, err2 := strconv.ParseFloat(m[2], 64)
	if err1 != nil || err2 != nil || math.Abs(a) > 90 || math.Abs(b) > 180 {
		return nil, nil
	}
	return &a, &b
}

var wallClock = regexp.MustCompile(`^(\d{4})[-:](\d{2})[-:](\d{2})[T ](\d{2}):(\d{2}):(\d{2})`)

// ParseWallClock reads "2023-07-01T10:11:12+0100" / "2023:07:01 10:11:12" ignoring the zone,
// returning the camera's wall-clock time as if it were UTC.
func ParseWallClock(s string) *time.Time {
	m := wallClock.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil || m[1] == "0000" {
		return nil
	}
	var v [6]int
	for i := 0; i < 6; i++ {
		v[i], _ = strconv.Atoi(m[i+1])
	}
	if v[1] < 1 || v[1] > 12 || v[2] < 1 || v[2] > 31 {
		return nil
	}
	t := time.Date(v[0], time.Month(v[1]), v[2], v[3], v[4], v[5], 0, time.UTC)
	return &t
}

func (t *Tools) ProbeVideo(ctx context.Context, path string) (*VideoInfo, error) {
	if !t.HasFFmpeg {
		return nil, ErrToolMissing
	}
	out, err := t.run(ctx, nil, t.FFprobe, "-v", "error", "-protocol_whitelist", "file", "-print_format", "json", "-show_format", "-show_streams", path)
	if err != nil {
		return nil, err
	}
	var p ffprobeOut
	if err := json.Unmarshal(out, &p); err != nil {
		return nil, err
	}
	if !formatAllowed(p.Format.FormatName) {
		return nil, fmt.Errorf("unsupported container %q", p.Format.FormatName)
	}
	vi := &VideoInfo{Container: p.Format.FormatName}
	vi.Duration, _ = strconv.ParseFloat(p.Format.Duration, 64)
	for _, s := range p.Streams {
		switch s.CodecType {
		case "video":
			if vi.VCodec != "" || s.Disposition.AttachedPic == 1 {
				continue
			}
			vi.VCodec, vi.PixFmt = s.CodecName, s.PixFmt
			vi.Width, vi.Height = s.Width, s.Height
			vi.FPS = parseRate(s.AvgFrameRate)
			if vi.FPS == 0 {
				vi.FPS = parseRate(s.RFrameRate)
			}
			for _, sd := range s.SideData {
				if sd.Rotation != 0 {
					vi.Rotation = ((int(math.Round(sd.Rotation)) % 360) + 360) % 360
				}
			}
			if r, ok := s.Tags["rotate"]; ok && vi.Rotation == 0 {
				n, _ := strconv.Atoi(r)
				vi.Rotation = ((n % 360) + 360) % 360
			}
			vi.HDR = s.ColorTransfer == "smpte2084" || s.ColorTransfer == "arib-std-b67"
			if d, _ := strconv.ParseFloat(s.Duration, 64); vi.Duration == 0 && d > 0 {
				vi.Duration = d
			}
		case "audio":
			if vi.ACodec == "" {
				vi.ACodec = s.CodecName
				vi.HasAudio = true
			}
		}
	}
	if vi.VCodec == "" {
		return nil, fmt.Errorf("no video stream")
	}
	if vi.Rotation == 90 || vi.Rotation == 270 {
		vi.Width, vi.Height = vi.Height, vi.Width
	}
	tags := lowerKeys(p.Format.Tags)
	if v, ok := tags["com.apple.quicktime.creationdate"]; ok {
		vi.Created = ParseWallClock(v)
	}
	if vi.Created == nil {
		if v, ok := tags["creation_time"]; ok {
			vi.Created = ParseWallClock(v)
		}
	}
	for _, k := range []string{"com.apple.quicktime.location.iso6709", "location", "location-eng"} {
		if v, ok := tags[k]; ok {
			if la, lo := parseISO6709(v); la != nil {
				vi.Lat, vi.Lon = la, lo
				break
			}
		}
	}
	vi.ContentID = tags["com.apple.quicktime.content.identifier"]
	return vi, nil
}

// DirectPlayable reports whether browsers can play this file as-is.
func DirectPlayable(ext string, vi *VideoInfo) bool {
	if vi == nil || vi.PixFmt != "yuv420p" || vi.HDR {
		return false
	}
	isMP4 := strings.Contains(vi.Container, "mp4") || strings.Contains(vi.Container, "mov")
	switch {
	case isMP4 && (ext == "mp4" || ext == "m4v" || ext == "mov"):
		return vi.VCodec == "h264" && (vi.ACodec == "" || vi.ACodec == "aac" || vi.ACodec == "mp3")
	case strings.Contains(vi.Container, "webm"):
		return (vi.VCodec == "vp8" || vi.VCodec == "vp9" || vi.VCodec == "av1") && (vi.ACodec == "" || vi.ACodec == "opus" || vi.ACodec == "vorbis")
	}
	return false
}

var sizeRe = regexp.MustCompile(`(\d+)x(\d+)`)

// ImageDims returns stored (possibly un-rotated) pixel dimensions.
func (t *Tools) ImageDims(ctx context.Context, path string) (w, h int, err error) {
	if t.HasVips {
		out, e := t.run(ctx, vipsEnv, t.VipsHeader, path)
		if e == nil {
			if m := sizeRe.FindStringSubmatch(string(out)); m != nil {
				w, _ = strconv.Atoi(m[1])
				h, _ = strconv.Atoi(m[2])
				if w > 0 && h > 0 {
					return w, h, nil
				}
			}
		}
	}
	if t.HasFFmpeg {
		out, e := t.run(ctx, nil, t.FFprobe, "-v", "error", "-protocol_whitelist", "file", "-select_streams", "v:0", "-show_entries", "stream=width,height", "-of", "csv=p=0:s=x", path)
		if e == nil {
			if m := sizeRe.FindStringSubmatch(string(out)); m != nil {
				w, _ = strconv.Atoi(m[1])
				h, _ = strconv.Atoi(m[2])
				return w, h, nil
			}
		}
	}
	return 0, 0, fmt.Errorf("cannot determine image size")
}

// PageCount returns the number of frames/pages (>1 means animated for gif/webp).
func (t *Tools) PageCount(ctx context.Context, path string) int {
	if !t.HasVips {
		return 0
	}
	out, err := t.run(ctx, vipsEnv, t.VipsHeader, "-f", "n-pages", path)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return n
}

// IsHDR reports whether the first video stream uses an HDR transfer function (PQ or HLG).
func (t *Tools) IsHDR(ctx context.Context, path string) bool {
	if !t.HasFFmpeg {
		return false
	}
	out, err := t.run(ctx, nil, t.FFprobe, "-v", "error", "-protocol_whitelist", "file", "-select_streams", "v:0", "-show_entries", "stream=color_transfer", "-of", "csv=p=0", path)
	if err != nil {
		return false
	}
	v := strings.TrimSpace(string(out))
	return v == "smpte2084" || v == "arib-std-b67"
}
