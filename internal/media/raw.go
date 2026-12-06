package media

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Camera RAW support.
//
// Browsers cannot show RAW files, so every RAW gets a "working image": an upright, sRGB-able
// JPEG/TIFF that the normal thumbnail/preview/edit pipeline consumes. In order of preference:
//
//  1. the largest JPEG embedded by the camera (JpgFromRaw / PreviewImage / OtherImage) - this is the
//     camera's own rendering, instant to extract and what most galleries show;
//  2. when that preview is too small to be useful at lightbox size, a real decode through LibRaw
//     (dcraw_emu) if installed - half-size for previews, full-size for edit exports;
//  3. the small embedded preview if the decode is unavailable or fails.
//
// The original file is never modified.

// rawExts lists the RAW formats accepted for upload (extension -> mime).
var rawExts = map[string]string{
	"dng": "image/x-adobe-dng", "cr2": "image/x-canon-cr2", "cr3": "image/x-canon-cr3", "crw": "image/x-canon-crw",
	"nef": "image/x-nikon-nef", "nrw": "image/x-nikon-nrw", "arw": "image/x-sony-arw", "sr2": "image/x-sony-sr2", "srf": "image/x-sony-srf",
	"orf": "image/x-olympus-orf", "rw2": "image/x-panasonic-rw2", "rwl": "image/x-leica-rwl", "raf": "image/x-fuji-raf",
	"pef": "image/x-pentax-pef", "srw": "image/x-samsung-srw", "x3f": "image/x-sigma-x3f", "3fr": "image/x-hasselblad-3fr",
	"fff": "image/x-hasselblad-fff", "erf": "image/x-epson-erf", "mrw": "image/x-minolta-mrw", "kdc": "image/x-kodak-kdc",
	"dcr": "image/x-kodak-dcr", "iiq": "image/x-phaseone-iiq", "mef": "image/x-mamiya-mef", "mos": "image/x-leaf-mos",
}

// RawExtensions returns the accepted RAW extensions (for the frontend and docs).
func RawExtensions() []string {
	out := make([]string, 0, len(rawExts))
	for k := range rawExts {
		out = append(out, k)
	}
	return out
}

type rawMeta struct {
	Orientation int // EXIF orientation of the RAW (0 = unknown)
	W, H        int // sensor dimensions as stored (0 = unknown)
}

func (t *Tools) readRawMeta(ctx context.Context, src string) rawMeta {
	var m rawMeta
	out, err := t.run(ctx, nil, t.Exiftool, "-j", "-n", "-Orientation", "-ImageSize", "-ImageWidth", "-ImageHeight", "--", src)
	if err != nil {
		return m
	}
	var arr []map[string]any
	if json.Unmarshal(out, &arr) != nil || len(arr) == 0 {
		return m
	}
	r := arr[0]
	m.Orientation = int(num(r["Orientation"]))
	if s, ok := r["ImageSize"].(string); ok {
		if p := sizeRe.FindStringSubmatch(strings.Replace(s, " ", "x", 1)); p != nil {
			m.W, _ = strconv.Atoi(p[1])
			m.H, _ = strconv.Atoi(p[2])
		}
	}
	if m.W == 0 || m.H == 0 {
		m.W, m.H = int(num(r["ImageWidth"])), int(num(r["ImageHeight"]))
	}
	return m
}

type rawCand struct {
	path string
	w, h int
}

// embeddedPreviews extracts every embedded JPEG and returns them largest first.
func (t *Tools) embeddedPreviews(ctx context.Context, src, workDir string) []rawCand {
	var cands []rawCand
	for i, tag := range []string{"-JpgFromRaw", "-PreviewImage", "-OtherImage", "-ThumbnailImage"} {
		out, err := t.run(ctx, nil, t.Exiftool, "-b", tag, "--", src)
		if err != nil || len(out) < 1024 || !bytes.HasPrefix(out, []byte{0xff, 0xd8}) {
			continue
		}
		p := filepath.Join(workDir, fmt.Sprintf("cand-%d.jpg", i))
		if writeFile(p, out) != nil {
			continue
		}
		w, h, err := t.ImageDims(ctx, p)
		if err != nil || w == 0 {
			os.Remove(p)
			continue
		}
		cands = append(cands, rawCand{p, w, h})
	}
	// largest first (insertion sort; at most four entries)
	for i := 1; i < len(cands); i++ {
		for j := i; j > 0 && cands[j].w*cands[j].h > cands[j-1].w*cands[j-1].h; j-- {
			cands[j], cands[j-1] = cands[j-1], cands[j]
		}
	}
	return cands
}

// orientationFor decides which EXIF orientation the extracted JPEG needs so that it displays upright.
// Cameras are inconsistent: some previews are stored sensor-oriented with no tag, some carry the tag,
// some are already rotated. The aspect ratio against the RAW's sensor dimensions tells them apart.
func orientationFor(own int, c rawCand, m rawMeta) int {
	o := m.Orientation
	if o < 1 || o > 8 {
		o = 1
	}
	if o >= 5 { // the image needs a 90 degree turn
		sensorLandscape := m.W >= m.H
		prevLandscape := c.w >= c.h
		square := func(w, h int) bool { return w*100 < h*105 && h*100 < w*105 }
		if m.W > 0 && !square(m.W, m.H) && !square(c.w, c.h) && prevLandscape != sensorLandscape {
			return 1 // the preview was already rotated by the camera
		}
		return o
	}
	if own != 0 {
		return own // trust the tag the camera wrote into the preview
	}
	return o
}

func (t *Tools) setOrientation(ctx context.Context, path string, want int) {
	cur := 0
	if out, err := t.run(ctx, nil, t.Exiftool, "-n", "-s3", "-Orientation", "--", path); err == nil {
		cur, _ = strconv.Atoi(strings.TrimSpace(string(out)))
	}
	if want == cur || (want == 1 && cur == 0) {
		return
	}
	_, _ = t.run(ctx, nil, t.Exiftool, "-overwrite_original", "-n", "-Orientation="+strconv.Itoa(want), "--", path)
}

// RawWorkingImage returns a path (inside workDir) to an upright image made from a RAW file.
// full asks for a full-resolution decode when one is needed (edit exports); previews use half size.
func (t *Tools) RawWorkingImage(ctx context.Context, src, workDir string, full bool) (string, error) {
	var meta rawMeta
	var cands []rawCand
	if t.HasExif {
		meta = t.readRawMeta(ctx, src)
		cands = t.embeddedPreviews(ctx, src, workDir)
	}
	want := t.PreviewSize
	if sl := max(meta.W, meta.H); sl > 0 && sl/2 < want {
		want = sl / 2
	}
	good := len(cands) > 0 && max(cands[0].w, cands[0].h)*10 >= want*9
	if good {
		return t.finishCandidate(ctx, cands[0], meta), nil
	}
	if t.HasLibRaw {
		tiff := filepath.Join(workDir, "decoded.tiff")
		args := []string{"-w", "-T", "-o", "1", "-Z", tiff}
		if !full {
			args = append([]string{"-h"}, args...)
		}
		if _, err := t.run(ctx, nil, t.DcrawEmu, append(args, src)...); err == nil {
			if st, e := os.Stat(tiff); e == nil && st.Size() > 0 {
				return tiff, nil // LibRaw already applied the camera's orientation
			}
		} else if ctx.Err() != nil {
			return "", ctx.Err()
		}
	}
	if len(cands) > 0 {
		return t.finishCandidate(ctx, cands[0], meta), nil
	}
	if !t.HasExif && !t.HasLibRaw {
		return "", ErrToolMissing
	}
	return "", fmt.Errorf("RAW file has no usable embedded preview and could not be decoded (install libraw-bin for dcraw_emu)")
}

func (t *Tools) finishCandidate(ctx context.Context, c rawCand, meta rawMeta) string {
	own := 0
	if out, err := t.run(ctx, nil, t.Exiftool, "-n", "-s3", "-Orientation", "--", c.path); err == nil {
		own, _ = strconv.Atoi(strings.TrimSpace(string(out)))
	}
	t.setOrientation(ctx, c.path, orientationFor(own, c, meta))
	return c.path
}
