package media

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

// Layout describes where derived files for a content hash live.
type Layout struct {
	Dir string // derived dir for this sha
	Ext string // webp | jpg
}

func (l Layout) Thumb() string   { return filepath.Join(l.Dir, "thumb."+l.Ext) }
func (l Layout) Preview() string { return filepath.Join(l.Dir, "preview."+l.Ext) }
func (l Layout) Poster() string  { return filepath.Join(l.Dir, "poster."+l.Ext) }
func (l Layout) Web() string     { return filepath.Join(l.Dir, "web.mp4") }
func (l Layout) Filmstrip() string {
	return filepath.Join(l.Dir, "filmstrip.jpg")
}
func (l Layout) Face(id int64) string {
	return filepath.Join(l.Dir, "face_"+strconv.FormatInt(id, 10)+".jpg")
}

// ResizeImage writes a downscaled, metadata-stripped, sRGB copy of src (first frame only).
func (t *Tools) ResizeImage(ctx context.Context, src, dst string, maxDim, quality int) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := tmpName(dst)
	defer os.Remove(tmp)
	if t.HasVips {
		d := strconv.Itoa(maxDim)
		_, err := t.run(ctx, vipsEnv, t.Vips, "thumbnail", src, fmt.Sprintf("%s[Q=%d,strip]", tmp, quality), d, "--height", d, "--size", "down", "--export-profile", "srgb")
		if err == nil {
			return publish(tmp, dst)
		}
		if !t.HasFFmpeg {
			return err
		}
	}
	if !t.HasFFmpeg {
		return ErrToolMissing
	}
	vf := fmt.Sprintf("scale=w='min(%d,iw)':h='min(%d,ih)':force_original_aspect_ratio=decrease", maxDim, maxDim)
	args := []string{"-nostdin", "-y", "-v", "error", "-protocol_whitelist", "file", "-i", src, "-vf", vf, "-frames:v", "1", "-update", "1", "-map_metadata", "-1"}
	args = append(args, stillCodec(filepath.Ext(dst), quality)...)
	args = append(args, tmp)
	if _, err := t.run(ctx, nil, t.FFmpeg, args...); err != nil {
		return err
	}
	return publish(tmp, dst)
}

func stillCodec(ext string, quality int) []string {
	switch ext {
	case ".webp":
		return []string{"-c:v", "libwebp", "-quality", strconv.Itoa(quality)}
	case ".png":
		return []string{"-c:v", "png"}
	default:
		q := 2 + (100-quality)/10
		if q > 31 {
			q = 31
		}
		return []string{"-c:v", "mjpeg", "-pix_fmt", "yuvj420p", "-q:v", strconv.Itoa(q)}
	}
}

// ImageDerived creates preview + thumbnail for a still image. Thumbnails are cut
// from the preview so large originals are decoded only once.
func (t *Tools) ImageDerived(ctx context.Context, src, ext string, l Layout) error {
	in := src
	if IsRaw(ext) {
		if err := os.MkdirAll(l.Dir, 0o755); err != nil {
			return err
		}
		work, err := os.MkdirTemp(l.Dir, "raw-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(work)
		if in, err = t.RawWorkingImage(ctx, src, work, false); err != nil {
			return err
		}
	}
	if err := t.ResizeImage(ctx, in, l.Preview(), t.PreviewSize, 82); err != nil {
		return fmt.Errorf("preview: %w", err)
	}
	if err := t.ResizeImage(ctx, l.Preview(), l.Thumb(), t.ThumbSize, 78); err != nil {
		return fmt.Errorf("thumb: %w", err)
	}
	return nil
}

// VideoDerived extracts a poster frame and thumbnail.
func (t *Tools) VideoDerived(ctx context.Context, src string, dur float64, hdr bool, l Layout) error {
	if !t.HasFFmpeg {
		return ErrToolMissing
	}
	if err := os.MkdirAll(l.Dir, 0o755); err != nil {
		return err
	}
	at := dur * 0.1
	if at > 3 {
		at = 3
	}
	poster := l.Poster()
	tmp := tmpName(poster)
	defer os.Remove(tmp)
	d := t.PreviewSize
	if d > 1600 {
		d = 1600
	}
	try := func(at float64) error {
		vf := t.hdrPrefix(hdr) + fmt.Sprintf("scale=w='min(%d,iw)':h='min(%d,ih)':force_original_aspect_ratio=decrease:force_divisible_by=2", d, d)
		args := []string{"-nostdin", "-y", "-v", "error", "-protocol_whitelist", "file", "-ss", strconv.FormatFloat(at, 'f', 3, 64), "-i", src, "-frames:v", "1", "-update", "1", "-vf", vf, "-map_metadata", "-1"}
		args = append(args, stillCodec(filepath.Ext(poster), 80)...)
		args = append(args, tmp)
		_, err := t.run(ctx, nil, t.FFmpeg, args...)
		if err == nil {
			if st, e := os.Stat(tmp); e != nil || st.Size() == 0 {
				return fmt.Errorf("no frame at %.2fs", at)
			}
		}
		return err
	}
	if err := try(at); err != nil {
		if err2 := try(0); err2 != nil {
			return err2
		}
	}
	if err := publish(tmp, poster); err != nil {
		return err
	}
	return t.ResizeImage(ctx, poster, l.Thumb(), t.ThumbSize, 78)
}

// Filmstrip builds a horizontal contact sheet of n frames (used by the trim editor).
func (t *Tools) Filmstrip(ctx context.Context, src string, dur float64, n int, hdr bool, l Layout) error {
	if !t.HasFFmpeg {
		return ErrToolMissing
	}
	dir, err := os.MkdirTemp("", "filmstrip-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if dur <= 0 {
		dur = 1
	}
	for i := 0; i < n; i++ {
		at := dur * (float64(i) + 0.5) / float64(n)
		out := filepath.Join(dir, fmt.Sprintf("f%02d.jpg", i))
		_, err := t.run(ctx, nil, t.FFmpeg, "-nostdin", "-y", "-v", "error", "-protocol_whitelist", "file", "-ss", strconv.FormatFloat(at, 'f', 3, 64), "-i", src,
			"-frames:v", "1", "-update", "1", "-vf", t.hdrPrefix(hdr)+"scale=-2:90,format=yuvj420p", "-q:v", "5", out)
		if err != nil {
			return err
		}
	}
	tmp := tmpName(l.Filmstrip())
	defer os.Remove(tmp)
	_, err = t.run(ctx, nil, t.FFmpeg, "-nostdin", "-y", "-v", "error", "-framerate", "1", "-i", filepath.Join(dir, "f%02d.jpg"),
		"-vf", fmt.Sprintf("tile=%dx1", n), "-frames:v", "1", "-update", "1", "-q:v", "5", tmp)
	if err != nil {
		return err
	}
	return publish(tmp, l.Filmstrip())
}

// FaceCrop cuts a square-ish crop around a normalised face box from the preview image.
func (t *Tools) FaceCrop(ctx context.Context, preview, dst string, x, y, w, h float64) error {
	if !t.HasFFmpeg {
		return ErrToolMissing
	}
	// pad the box by 35% and keep it inside the frame
	cx, cy := x+w/2, y+h/2
	s := maxf(w, h) * 1.35
	x0, y0 := clampf(cx-s/2, 0, 1), clampf(cy-s/2, 0, 1)
	cw, ch := minf(s, 1-x0), minf(s, 1-y0)
	vf := fmt.Sprintf("crop=iw*%.5f:ih*%.5f:iw*%.5f:ih*%.5f,scale=160:160:force_original_aspect_ratio=increase,crop=160:160", cw, ch, x0, y0)
	tmp := tmpName(dst)
	defer os.Remove(tmp)
	if _, err := t.run(ctx, nil, t.FFmpeg, "-nostdin", "-y", "-v", "error", "-protocol_whitelist", "file", "-i", preview, "-vf", vf, "-frames:v", "1", "-update", "1",
		"-pix_fmt", "yuvj420p", "-q:v", "4", tmp); err != nil {
		return err
	}
	return publish(tmp, dst)
}

func maxf(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
func minf(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
func clampf(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
