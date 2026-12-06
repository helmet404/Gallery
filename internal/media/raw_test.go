package media

import (
	"sort"
	"testing"
)

func TestRawClassification(t *testing.T) {
	for _, name := range []string{"IMG_0001.CR2", "DSC_1.nef", "a.ARW", "x.dng", "p.rw2", "f.raf", "o.orf", "c.cr3", "s.x3f"} {
		kind, ok := Classify(name)
		if !ok || kind != "image" {
			t.Errorf("%s: want image, got %q ok=%v", name, kind, ok)
		}
	}
	for _, ext := range RawExtensions() {
		if !IsRaw(ext) {
			t.Errorf("%s is listed but IsRaw says no", ext)
		}
		if MimeFor(ext) == "" {
			t.Errorf("%s has no mime type", ext)
		}
	}
	if IsRaw("jpg") || IsRaw("tiff") || IsRaw("heic") {
		t.Error("ordinary image formats must not be treated as RAW")
	}
	exts := RawExtensions()
	sort.Strings(exts)
	if len(exts) < 20 {
		t.Errorf("suspiciously few RAW extensions: %v", exts)
	}
}

func TestOrientationFor(t *testing.T) {
	landscape := rawCand{w: 1600, h: 1067}
	portrait := rawCand{w: 1067, h: 1600}
	square := rawCand{w: 1000, h: 1000}
	sensor := rawMeta{W: 4256, H: 2832} // sensor stored landscape
	cases := []struct {
		name string
		own  int
		c    rawCand
		m    rawMeta
		want int
	}{
		{"upright RAW, untagged preview", 0, landscape, rawMeta{Orientation: 1, W: 4256, H: 2832}, 1},
		{"unknown orientation falls back to 1", 0, landscape, rawMeta{Orientation: 0, W: 4256, H: 2832}, 1},
		{"garbage orientation falls back to 1", 0, landscape, rawMeta{Orientation: 42, W: 4256, H: 2832}, 1},
		{"portrait shot, sensor-shaped preview needs the RAW tag", 0, landscape, rawMeta{Orientation: 6, W: 4256, H: 2832}, 6},
		{"portrait shot, camera already rotated the preview", 0, portrait, rawMeta{Orientation: 6, W: 4256, H: 2832}, 1},
		{"other rotation, preview already upright", 0, portrait, rawMeta{Orientation: 8, W: 4256, H: 2832}, 1},
		{"preview carries its own tag and the RAW is upright", 6, landscape, sensor, 6},
		{"square preview cannot be judged, trust the RAW tag", 0, square, rawMeta{Orientation: 6, W: 4256, H: 2832}, 6},
		{"square sensor cannot be judged either", 0, portrait, rawMeta{Orientation: 6, W: 3000, H: 3000}, 6},
		{"sensor size unknown, trust the RAW tag", 0, portrait, rawMeta{Orientation: 6}, 6},
	}
	for _, tc := range cases {
		if got := orientationFor(tc.own, tc.c, tc.m); got != tc.want {
			t.Errorf("%s: orientationFor = %d, want %d", tc.name, got, tc.want)
		}
	}
}
