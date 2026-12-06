// Package media wraps ffmpeg, libvips and exiftool: probing, derived files,
// edit rendering and metadata handling. Everything is executed without a shell,
// niced, process-group-killed on cancel, and restricted to local files.
package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type Tools struct {
	FFmpeg, FFprobe, Vips, VipsHeader, Exiftool string
	DcrawEmu                                    string // LibRaw's dcraw_emu, optional (RAW decode fallback)
	HasFFmpeg, HasVips, HasExif, HasZscale      bool
	HasLibRaw                                   bool

	DerivedExt  string // webp or jpg
	ThumbSize   int
	PreviewSize int
	VideoCRF    int
	VideoPreset string
	MaxWebH     int
}

type Options struct {
	FFmpeg, FFprobe, Vips, VipsHeader, Exiftool string
	DcrawEmu                                    string
	ThumbSize, PreviewSize, VideoCRF, MaxWebH   int
	VideoPreset                                 string
}

// Detect locates the external tools and probes what they can do.
func Detect(o Options) *Tools {
	t := &Tools{FFmpeg: o.FFmpeg, FFprobe: o.FFprobe, Vips: o.Vips, VipsHeader: o.VipsHeader, Exiftool: o.Exiftool, DcrawEmu: o.DcrawEmu,
		ThumbSize: o.ThumbSize, PreviewSize: o.PreviewSize, VideoCRF: o.VideoCRF, VideoPreset: o.VideoPreset, MaxWebH: o.MaxWebH}
	has := func(b string) bool { _, err := exec.LookPath(b); return err == nil }
	t.HasFFmpeg = has(t.FFmpeg) && has(t.FFprobe)
	t.HasVips = has(t.Vips) && has(t.VipsHeader)
	t.HasExif = has(t.Exiftool)
	t.HasLibRaw = t.DcrawEmu != "" && has(t.DcrawEmu)
	t.DerivedExt = "jpg"
	if t.HasFFmpeg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if out, err := t.run(ctx, nil, t.FFmpeg, "-hide_banner", "-filters"); err == nil {
			t.HasZscale = bytes.Contains(out, []byte(" zscale ")) && bytes.Contains(out, []byte(" tonemap "))
		}
	}
	// pick WebP when the available encoder can actually produce it
	dir, err := os.MkdirTemp("", "gallery-probe-*")
	if err == nil {
		defer os.RemoveAll(dir)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		dst := filepath.Join(dir, "t.webp")
		if t.HasVips {
			if _, err := t.run(ctx, vipsEnv, t.Vips, "black", dst+"[Q=50]", "16", "16"); err == nil {
				t.DerivedExt = "webp"
			}
		} else if t.HasFFmpeg {
			if _, err := t.run(ctx, nil, t.FFmpeg, "-nostdin", "-y", "-v", "error", "-f", "lavfi", "-i", "color=c=red:s=16x16", "-frames:v", "1", "-c:v", "libwebp", dst); err == nil {
				t.DerivedExt = "webp"
			}
		}
	}
	return t
}

func (t *Tools) Summary() string {
	yn := func(b bool) string {
		if b {
			return "yes"
		}
		return "NO"
	}
	return fmt.Sprintf("ffmpeg=%s libvips=%s exiftool=%s libraw=%s hdr-tonemap=%s derived=%s", yn(t.HasFFmpeg), yn(t.HasVips), yn(t.HasExif), yn(t.HasLibRaw), yn(t.HasZscale), t.DerivedExt)
}

// libvips: refuse loaders that are not safe for untrusted input (SVG, PDF, ImageMagick...).
var vipsEnv = []string{"VIPS_BLOCK_UNTRUSTED=1", "VIPS_CONCURRENCY=2"}

type CmdError struct {
	Bin    string
	Err    error
	Stderr string
}

func (e *CmdError) Error() string {
	s := strings.TrimSpace(e.Stderr)
	if len(s) > 800 {
		s = s[len(s)-800:]
	}
	return fmt.Sprintf("%s: %v: %s", filepath.Base(e.Bin), e.Err, s)
}
func (e *CmdError) Unwrap() error { return e.Err }

// run executes a command, capturing stdout. The process runs in its own group at
// a lower priority, and is killed (with children) when ctx is done.
func (t *Tools) run(ctx context.Context, env []string, bin string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(os.Environ(), env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 3 * time.Second
	if err := cmd.Start(); err != nil {
		return nil, &CmdError{Bin: bin, Err: err}
	}
	_ = syscall.Setpriority(syscall.PRIO_PROCESS, cmd.Process.Pid, 10)
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return stdout.Bytes(), &CmdError{Bin: bin, Err: err, Stderr: stderr.String()}
	}
	return stdout.Bytes(), nil
}

var ErrToolMissing = errors.New("required tool is not installed")

func tmpName(dst string) string {
	ext := filepath.Ext(dst)
	return strings.TrimSuffix(dst, ext) + ".tmp" + ext
}

// atomically publish tmp as dst
func publish(tmp, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func writeFile(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

// toneMapChain converts PQ/HLG (BT.2020) frames to SDR BT.709. It must run before any other filter so that
// scaling, colour sliders and filters operate on SDR pixels. Needs ffmpeg built with zimg (zscale).
const toneMapChain = "zscale=t=linear:npl=100,format=gbrpf32le,zscale=p=bt709,tonemap=tonemap=hable:desat=0,zscale=t=bt709:m=bt709:r=tv"

// hdrPrefix returns the tone-mapping filters (with trailing comma) for HDR sources, else "".
func (t *Tools) hdrPrefix(hdr bool) string {
	if hdr && t.HasZscale {
		return toneMapChain + ","
	}
	return ""
}
