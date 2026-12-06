package media

import (
	"strings"
	"testing"
)

func TestClassify(t *testing.T) {
	cases := map[string]string{
		"a.JPG": "image", "b.heic": "image", "c.HEIF": "image", "d.tiff": "image", "e.webp": "image", "f.gif": "image", "g.png": "image",
		"h.mp4": "video", "i.MOV": "video", "j.mkv": "video", "k.webm": "video", "l.avi": "video",
	}
	for name, want := range cases {
		got, ok := Classify(name)
		if !ok || got != want {
			t.Errorf("Classify(%q) = %q,%v want %q", name, got, ok, want)
		}
	}
	for _, bad := range []string{"x.exe", "x.html", "x.svg", "x.php", "noext", "x.txt", "x.pdf"} {
		if _, ok := Classify(bad); ok {
			t.Errorf("Classify(%q) should be rejected", bad)
		}
	}
}

func TestSniffBad(t *testing.T) {
	for _, s := range []string{"<html>", "  <?xml", "#!/bin/sh", "MZ\x90", "\x7fELF", "PK\x03\x04", "%PDF-1.7", "{\"a\":1}"} {
		if !SniffBad([]byte(s)) {
			t.Errorf("SniffBad(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"\xff\xd8\xff\xe0", "\x89PNG\r\n", "GIF89a", "RIFF....WEBP", "\x00\x00\x00\x18ftypheic"} {
		if SniffBad([]byte(s)) {
			t.Errorf("SniffBad(%q) = true, want false", s)
		}
	}
}

func TestSafeName(t *testing.T) {
	cases := map[string]string{
		"../../etc/passwd": "passwd", "a\\b\\c.jpg": "c.jpg", "": "upload", "..": "upload", "  x.png ": "x.png", "bad\x00name.jpg": "badname.jpg",
	}
	for in, want := range cases {
		if got := SafeName(in); got != want {
			t.Errorf("SafeName(%q) = %q want %q", in, got, want)
		}
	}
	long := strings.Repeat("a", 400) + ".jpeg"
	if got := SafeName(long); len(got) > 200 || !strings.HasSuffix(got, ".jpeg") {
		t.Errorf("long name not shortened correctly: %d %q", len(got), got[len(got)-8:])
	}
}

func TestEditValidate(t *testing.T) {
	o := &EditOps{Rotate: 450}
	if err := o.Validate(); err != nil || o.Rotate != 90 {
		t.Errorf("rotate 450 should normalise to 90, got %d err=%v", o.Rotate, err)
	}
	if err := (&EditOps{Rotate: 45}).Validate(); err == nil {
		t.Error("rotate 45 must be rejected")
	}
	if err := (&EditOps{Filter: "nope; rm -rf"}).Validate(); err == nil {
		t.Error("unknown filter must be rejected (no filter-string injection)")
	}
	o = &EditOps{Crop: &Crop{X: 0, Y: 0, W: 1, H: 1}}
	o.Validate()
	if o.Crop != nil {
		t.Error("full-frame crop should be dropped")
	}
	o = &EditOps{Crop: &Crop{X: 0.9, Y: -1, W: 0.9, H: 5}}
	o.Validate()
	if c := o.Crop; c == nil || c.X+c.W > 1.0001 || c.Y < 0 || c.Y+c.H > 1.0001 {
		t.Errorf("crop must be clamped into the frame: %+v", o.Crop)
	}
	o = &EditOps{Brightness: 900, Contrast: -900, Gamma: 99}
	o.Validate()
	if o.Brightness != 100 || o.Contrast != -100 || o.Gamma != 3 {
		t.Errorf("values should be clamped: %+v", o)
	}
	if err := (&EditOps{Trim: &Trim{Start: 5, End: 2}}).Validate(); err == nil {
		t.Error("trim end before start must be rejected")
	}
}

func TestFilterChainOrder(t *testing.T) {
	o := &EditOps{Rotate: 90, FlipH: true, Crop: &Crop{X: .1, Y: .1, W: .5, H: .5}, Brightness: 20, Filter: "sepia"}
	if err := o.Validate(); err != nil {
		t.Fatal(err)
	}
	vf := o.FilterChain(false, false)
	i, j, k := strings.Index(vf, "transpose=1"), strings.Index(vf, "hflip"), strings.Index(vf, "crop=")
	if i < 0 || j < 0 || k < 0 || !(i < j && j < k) {
		t.Errorf("expected rotate, then flip, then crop in %q", vf)
	}
	if !strings.Contains(vf, "brightness=") || !strings.Contains(vf, "colorchannelmixer") {
		t.Errorf("colour ops missing from %q", vf)
	}
	if skip := o.FilterChain(false, true); strings.Contains(skip, "crop=") {
		t.Errorf("skipCrop must omit the crop: %q", skip)
	}
	if (&EditOps{}).HasAny(false) {
		t.Error("empty ops must report no edits")
	}
	if !(&EditOps{Mute: true}).HasAny(true) || (&EditOps{Mute: true}).HasAny(false) {
		t.Error("mute counts as an edit for videos only")
	}
}
