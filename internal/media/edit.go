package media

import (
	"bufio"
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Crop struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

type Trim struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// EditOps is the non-destructive recipe applied to a copy of the original.
// Slider values use -100..100 (0 = unchanged) unless noted.
type EditOps struct {
	Rotate     int     `json:"rotate"` // 0, 90, 180, 270 clockwise
	FlipH      bool    `json:"flip_h"`
	FlipV      bool    `json:"flip_v"`
	Crop       *Crop   `json:"crop,omitempty"` // normalised to the rotated frame
	Brightness float64 `json:"brightness"`
	Contrast   float64 `json:"contrast"`
	Saturation float64 `json:"saturation"`
	Hue        float64 `json:"hue"`    // degrees -180..180
	Warmth     float64 `json:"warmth"` // -100 cool .. 100 warm
	Gamma      float64 `json:"gamma"`
	Sharpen    float64 `json:"sharpen"`  // 0..100
	Blur       float64 `json:"blur"`     // 0..100
	Vignette   float64 `json:"vignette"` // 0..100
	Filter     string  `json:"filter"`
	MaxDim     int     `json:"max_dim"` // 0 = keep size
	// video only
	Trim     *Trim `json:"trim,omitempty"`
	Mute     bool  `json:"mute"`
	FastTrim bool  `json:"fast_trim"` // stream copy (keyframe-accurate), only when no visual edits
}

var presets = map[string]string{
	"bw":       "hue=s=0",
	"noir":     "hue=s=0,curves=preset=strong_contrast",
	"sepia":    "colorchannelmixer=.393:.769:.189:0:.349:.686:.168:0:.272:.534:.131",
	"vivid":    "eq=contrast=1.1:saturation=1.45",
	"warm":     "colorbalance=rs=.08:bs=-.08:rm=.10:bm=-.10:rh=.05:bh=-.05",
	"cool":     "colorbalance=rs=-.06:bs=.10:rm=-.06:bm=.12:rh=-.03:bh=.06",
	"fade":     "eq=contrast=0.88:brightness=0.05:saturation=0.75",
	"vintage":  "curves=preset=vintage",
	"dramatic": "curves=preset=strong_contrast,eq=saturation=0.85",
	"matte":    "curves=preset=lighter,eq=saturation=0.85:contrast=0.92",
}

func PresetNames() []string {
	return []string{"bw", "noir", "sepia", "vivid", "warm", "cool", "fade", "vintage", "dramatic", "matte"}
}

func f(v float64) string { return strconv.FormatFloat(v, 'f', 4, 64) }

func clamp(v, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, v)) }

// Validate normalises and bounds-checks the recipe.
func (o *EditOps) Validate() error {
	o.Rotate = ((o.Rotate % 360) + 360) % 360
	if o.Rotate%90 != 0 {
		return fmt.Errorf("rotate must be a multiple of 90")
	}
	if o.Filter != "" {
		if _, ok := presets[o.Filter]; !ok {
			return fmt.Errorf("unknown filter %q", o.Filter)
		}
	}
	if c := o.Crop; c != nil {
		c.X, c.Y = clamp(c.X, 0, 1), clamp(c.Y, 0, 1)
		c.W, c.H = clamp(c.W, 0.01, 1-c.X), clamp(c.H, 0.01, 1-c.Y)
		if c.W >= 0.999 && c.H >= 0.999 {
			o.Crop = nil
		}
	}
	o.Brightness, o.Contrast, o.Saturation = clamp(o.Brightness, -100, 100), clamp(o.Contrast, -100, 100), clamp(o.Saturation, -100, 100)
	o.Hue, o.Warmth = clamp(o.Hue, -180, 180), clamp(o.Warmth, -100, 100)
	o.Sharpen, o.Blur, o.Vignette = clamp(o.Sharpen, 0, 100), clamp(o.Blur, 0, 100), clamp(o.Vignette, 0, 100)
	if o.Gamma != 0 {
		o.Gamma = clamp(o.Gamma, 0.3, 3)
	}
	if o.MaxDim < 0 || o.MaxDim > 16384 {
		o.MaxDim = 0
	}
	if t := o.Trim; t != nil {
		if t.Start < 0 {
			t.Start = 0
		}
		if t.End != 0 && t.End <= t.Start {
			return fmt.Errorf("trim end must be after start")
		}
	}
	return nil
}

func (o *EditOps) HasVisual() bool {
	return o.Rotate != 0 || o.FlipH || o.FlipV || o.Crop != nil || o.Brightness != 0 || o.Contrast != 0 || o.Saturation != 0 || o.Hue != 0 ||
		o.Warmth != 0 || (o.Gamma != 0 && o.Gamma != 1) || o.Sharpen != 0 || o.Blur != 0 || o.Vignette != 0 || o.Filter != "" || o.MaxDim != 0
}

func (o *EditOps) HasAny(isVideo bool) bool {
	if o.HasVisual() {
		return true
	}
	if isVideo {
		return o.Mute || (o.Trim != nil && (o.Trim.Start > 0 || o.Trim.End > 0))
	}
	return false
}

// FilterChain builds the ffmpeg -vf chain. skipCrop is used for the live editor preview.
func (o *EditOps) FilterChain(video, skipCrop bool) string {
	var c []string
	switch o.Rotate {
	case 90:
		c = append(c, "transpose=1")
	case 180:
		c = append(c, "hflip,vflip")
	case 270:
		c = append(c, "transpose=2")
	}
	if o.FlipH {
		c = append(c, "hflip")
	}
	if o.FlipV {
		c = append(c, "vflip")
	}
	if cr := o.Crop; cr != nil && !skipCrop {
		c = append(c, fmt.Sprintf("crop=w=trunc(iw*%s/2)*2:h=trunc(ih*%s/2)*2:x=trunc(iw*%s/2)*2:y=trunc(ih*%s/2)*2", f(cr.W), f(cr.H), f(cr.X), f(cr.Y)))
	}
	// colour
	eq := []string{}
	if o.Brightness != 0 {
		eq = append(eq, "brightness="+f(o.Brightness/100*0.4))
	}
	if o.Contrast != 0 {
		eq = append(eq, "contrast="+f(1+o.Contrast/100))
	}
	if o.Saturation != 0 {
		eq = append(eq, "saturation="+f(1+o.Saturation/100))
	}
	if o.Gamma != 0 && o.Gamma != 1 {
		eq = append(eq, "gamma="+f(o.Gamma))
	}
	if len(eq) > 0 {
		c = append(c, "eq="+strings.Join(eq, ":"))
	}
	if o.Hue != 0 {
		c = append(c, "hue=h="+f(o.Hue))
	}
	if o.Warmth != 0 {
		a := o.Warmth / 100 * 0.2
		c = append(c, fmt.Sprintf("colorbalance=rs=%s:rm=%s:rh=%s:bs=%s:bm=%s:bh=%s", f(a), f(a), f(a/2), f(-a), f(-a), f(-a/2)))
	}
	if p, ok := presets[o.Filter]; ok {
		c = append(c, p)
	}
	if o.Blur > 0 {
		c = append(c, "gblur=sigma="+f(o.Blur/100*8))
	}
	if o.Sharpen > 0 {
		c = append(c, "unsharp=luma_msize_x=5:luma_msize_y=5:luma_amount="+f(o.Sharpen/100*2))
	}
	if o.Vignette > 0 {
		c = append(c, "vignette=angle="+f(math.Pi/2*(1-0.85*o.Vignette/100)))
	}
	if o.MaxDim > 0 {
		c = append(c, fmt.Sprintf("scale=w='min(%d,iw)':h='min(%d,ih)':force_original_aspect_ratio=decrease", o.MaxDim, o.MaxDim))
	}
	if video {
		c = append(c, "scale=trunc(iw/2)*2:trunc(ih/2)*2")
	}
	return strings.Join(c, ",")
}

type EditResult struct {
	Path string
}

// RenderImage applies ops to a still. src is the original; it is normalised through
// libvips first (EXIF rotation, colour profile → sRGB, HEIC/TIFF decoding).
func (t *Tools) RenderImage(ctx context.Context, src, srcExt, outPath, format string, ops *EditOps, maxPreview int, skipCrop bool) error {
	if !t.HasFFmpeg {
		return ErrToolMissing
	}
	in := src
	workDir, err := os.MkdirTemp("", "gedit-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(workDir)
	if IsRaw(srcExt) {
		jp, err := t.RawWorkingImage(ctx, src, workDir, maxPreview == 0)
		if err != nil {
			return err
		}
		in = jp
	}
	if t.HasVips && maxPreview == 0 {
		norm := filepath.Join(workDir, "norm.png")
		if _, err := t.run(ctx, vipsEnv, t.Vips, "thumbnail", in, norm+"[compression=1]", "30000", "--height", "30000", "--size", "down", "--export-profile", "srgb"); err == nil {
			in = norm
		}
	}
	vf := ops.FilterChain(false, skipCrop)
	if maxPreview > 0 {
		s := fmt.Sprintf("scale=w='min(%d,iw)':h='min(%d,ih)':force_original_aspect_ratio=decrease", maxPreview, maxPreview)
		if vf != "" {
			vf += "," + s
		} else {
			vf = s
		}
	}
	if vf == "" {
		vf = "null"
	}
	args := []string{"-nostdin", "-y", "-v", "error", "-protocol_whitelist", "file", "-i", in, "-vf", vf, "-frames:v", "1", "-update", "1", "-map_metadata", "-1"}
	switch format {
	case "png":
		args = append(args, "-c:v", "png")
	case "webp":
		args = append(args, "-c:v", "libwebp", "-quality", "92")
	default:
		args = append(args, "-c:v", "mjpeg", "-pix_fmt", "yuvj420p", "-q:v", "2")
	}
	tmp := tmpName(outPath)
	defer os.Remove(tmp)
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	args = append(args, tmp)
	if _, err := t.run(ctx, nil, t.FFmpeg, args...); err != nil {
		return err
	}
	return publish(tmp, outPath)
}

// RenderVideoFrame renders one frame of a video with the visual ops applied (editor preview).
func (t *Tools) RenderVideoFrame(ctx context.Context, src string, at float64, ops *EditOps, maxDim int, skipCrop, hdr bool) ([]byte, error) {
	vf := ops.FilterChain(true, skipCrop)
	pre := t.hdrPrefix(hdr)
	s := fmt.Sprintf("scale=w='min(%d,iw)':h='min(%d,ih)':force_original_aspect_ratio=decrease", maxDim, maxDim)
	if vf != "" {
		vf += "," + s
	} else {
		vf = s
	}
	vf = pre + vf
	return t.run(ctx, nil, t.FFmpeg, "-nostdin", "-y", "-v", "error", "-protocol_whitelist", "file", "-ss", f(at), "-i", src, "-vf", vf,
		"-frames:v", "1", "-f", "image2pipe", "-c:v", "mjpeg", "-pix_fmt", "yuvj420p", "-q:v", "4", "-")
}

// RenderImageBytes renders a downscaled JPEG preview from an already-oriented source image.
func (t *Tools) RenderImageBytes(ctx context.Context, src string, ops *EditOps, maxDim int, skipCrop bool) ([]byte, error) {
	vf := ops.FilterChain(false, skipCrop)
	s := fmt.Sprintf("scale=w='min(%d,iw)':h='min(%d,ih)':force_original_aspect_ratio=decrease", maxDim, maxDim)
	if vf != "" {
		vf += "," + s
	} else {
		vf = s
	}
	return t.run(ctx, nil, t.FFmpeg, "-nostdin", "-y", "-v", "error", "-protocol_whitelist", "file", "-i", src, "-vf", vf,
		"-frames:v", "1", "-f", "image2pipe", "-c:v", "mjpeg", "-pix_fmt", "yuvj420p", "-q:v", "4", "-")
}

// runProgress runs ffmpeg with -progress and reports fraction complete.
func (t *Tools) runProgress(ctx context.Context, total float64, onProgress func(float64), args []string) error {
	full := append([]string{"-nostdin", "-y", "-hide_banner", "-v", "error", "-protocol_whitelist", "file", "-progress", "pipe:1", "-nostats"}, args...)
	// We need streaming stdout, so use a pipe rather than t.run's buffer.
	cmd := newCmd(ctx, t.FFmpeg, full)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr limitedBuf
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	reniceProc(cmd.Process.Pid)
	sc := bufio.NewScanner(stdout)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "out_time_us=") || strings.HasPrefix(line, "out_time_ms=") {
			us, _ := strconv.ParseFloat(strings.SplitN(line, "=", 2)[1], 64)
			if total > 0 && onProgress != nil {
				onProgress(clamp(us/1e6/total, 0, 0.999))
			}
		}
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &CmdError{Bin: t.FFmpeg, Err: err, Stderr: stderr.String()}
	}
	if onProgress != nil {
		onProgress(1)
	}
	return nil
}

func (t *Tools) x264Args(crf int) []string {
	return []string{"-c:v", "libx264", "-preset", t.VideoPreset, "-crf", strconv.Itoa(crf), "-pix_fmt", "yuv420p", "-profile:v", "high"}
}

// RenderVideo applies ops to a video (re-encode, or stream-copy trim).
func (t *Tools) RenderVideo(ctx context.Context, src, outPath string, vi *VideoInfo, ops *EditOps, onProgress func(float64)) error {
	if !t.HasFFmpeg {
		return ErrToolMissing
	}
	start, end := 0.0, vi.Duration
	if ops.Trim != nil {
		start = ops.Trim.Start
		if ops.Trim.End > 0 && ops.Trim.End < end {
			end = ops.Trim.End
		}
	}
	if end <= start {
		return fmt.Errorf("empty trim range")
	}
	length := end - start
	tmp := tmpName(outPath)
	defer os.Remove(tmp)
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	var args []string
	if start > 0 {
		args = append(args, "-ss", f(start))
	}
	args = append(args, "-i", src)
	if start > 0 || end < vi.Duration {
		args = append(args, "-t", f(length))
	}
	args = append(args, "-map", "0:v:0")
	if vi.HasAudio && !ops.Mute {
		args = append(args, "-map", "0:a:0")
	}
	if ops.FastTrim && !ops.HasVisual() {
		args = append(args, "-c", "copy", "-avoid_negative_ts", "make_zero")
	} else {
		pre := t.hdrPrefix(vi.HDR) // HDR sources are tone-mapped to SDR before any edit is applied
		if vf := ops.FilterChain(true, false); vf != "" {
			args = append(args, "-vf", pre+vf)
		} else {
			args = append(args, "-vf", pre+"scale=trunc(iw/2)*2:trunc(ih/2)*2")
		}
		args = append(args, t.x264Args(20)...)
		if vi.HasAudio && !ops.Mute {
			args = append(args, "-c:a", "aac", "-b:a", "192k")
		}
	}
	args = append(args, "-movflags", "+faststart", "-map_metadata", "0", tmp)
	if err := t.runProgress(ctx, length, onProgress, args); err != nil {
		return err
	}
	return publish(tmp, outPath)
}

// TranscodeWeb creates a browser-friendly H.264/AAC MP4.
func (t *Tools) TranscodeWeb(ctx context.Context, src, dst string, vi *VideoInfo, onProgress func(float64)) error {
	if !t.HasFFmpeg {
		return ErrToolMissing
	}
	tmp := tmpName(dst)
	defer os.Remove(tmp)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	build := func(tonemap bool) []string {
		vf := ""
		if tonemap {
			vf = toneMapChain + ","
		}
		vf += fmt.Sprintf("scale=-2:'min(%d,ih)',format=yuv420p", t.MaxWebH)
		args := []string{"-i", src, "-map", "0:v:0"}
		if vi.HasAudio {
			args = append(args, "-map", "0:a:0")
		}
		args = append(args, "-vf", vf)
		args = append(args, t.x264Args(t.VideoCRF)...)
		if vi.HasAudio {
			args = append(args, "-c:a", "aac", "-b:a", "160k", "-ac", "2")
		}
		args = append(args, "-movflags", "+faststart", "-max_muxing_queue_size", "2048", tmp)
		return args
	}
	useTM := vi.HDR && t.HasZscale
	err := t.runProgress(ctx, vi.Duration, onProgress, build(useTM))
	if err != nil && useTM && ctx.Err() == nil {
		err = t.runProgress(ctx, vi.Duration, onProgress, build(false))
	}
	if err != nil {
		return err
	}
	return publish(tmp, dst)
}
