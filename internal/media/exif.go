package media

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type Exif struct {
	Width, Height int
	Orientation   int
	Taken         *time.Time
	Lat, Lon      *float64
	Camera        string
	ContentID     string
	FrameCount    int
	Summary       map[string]any
}

var exifTags = []string{"-DateTimeOriginal", "-SubSecDateTimeOriginal", "-CreateDate", "-GPSLatitude", "-GPSLongitude", "-GPSAltitude",
	"-Make", "-Model", "-LensModel", "-Orientation", "-ImageWidth", "-ImageHeight", "-ExifImageWidth", "-ExifImageHeight",
	"-ISO", "-FNumber", "-ExposureTime", "-FocalLength", "-FocalLengthIn35mmFormat", "-Flash", "-ContentIdentifier", "-FrameCount",
	"-Software", "-ColorSpace", "-MIMEType", "-FileType", "-Artist", "-Copyright", "-ImageDescription", "-Rating"}

func num(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case string:
		f, _ := strconv.ParseFloat(x, 64)
		return f
	}
	return 0
}

func str(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return ""
}

// ReadExif extracts a curated metadata set using exiftool. Returns (nil, nil) when exiftool is absent.
func (t *Tools) ReadExif(ctx context.Context, path string) (*Exif, error) {
	if !t.HasExif {
		return nil, nil
	}
	args := append([]string{"-j", "-n", "-q", "-m", "-fast2", "-charset", "filename=utf8"}, exifTags...)
	args = append(args, "--", path)
	out, err := t.run(ctx, nil, t.Exiftool, args...)
	if err != nil && len(out) == 0 {
		return nil, err
	}
	var arr []map[string]any
	if err := json.Unmarshal(out, &arr); err != nil || len(arr) == 0 {
		return &Exif{Summary: map[string]any{}}, nil
	}
	m := arr[0]
	e := &Exif{Summary: map[string]any{}}
	for k, v := range m {
		if k == "SourceFile" {
			continue
		}
		e.Summary[k] = v
	}
	e.Width, e.Height = int(num(m["ImageWidth"])), int(num(m["ImageHeight"]))
	if e.Width == 0 {
		e.Width, e.Height = int(num(m["ExifImageWidth"])), int(num(m["ExifImageHeight"]))
	}
	e.Orientation = int(num(m["Orientation"]))
	for _, k := range []string{"DateTimeOriginal", "SubSecDateTimeOriginal", "CreateDate"} {
		if s := str(m[k]); s != "" {
			if tm := ParseWallClock(s); tm != nil {
				e.Taken = tm
				break
			}
		}
	}
	if la, ok := m["GPSLatitude"]; ok {
		if lo, ok := m["GPSLongitude"]; ok {
			a, b := num(la), num(lo)
			if (a != 0 || b != 0) && a >= -90 && a <= 90 && b >= -180 && b <= 180 {
				e.Lat, e.Lon = &a, &b
			}
		}
	}
	mk, md := str(m["Make"]), str(m["Model"])
	if md != "" && mk != "" && strings.HasPrefix(strings.ToLower(md), strings.ToLower(mk)) {
		mk = ""
	}
	e.Camera = strings.TrimSpace(mk + " " + md)
	e.ContentID = str(m["ContentIdentifier"])
	e.FrameCount = int(num(m["FrameCount"]))
	return e, nil
}

func (e *Exif) JSON() string {
	if e == nil {
		return ""
	}
	b, _ := json.Marshal(e.Summary)
	if len(b) > 32*1024 {
		return ""
	}
	return string(b)
}

// MetaWrite describes metadata to embed into a file.
type MetaWrite struct {
	Title, Description string
	Taken              *time.Time
	Lat, Lon           *float64
}

// WriteMetadata embeds metadata into path in place (used on files we created or temp copies).
func (t *Tools) WriteMetadata(ctx context.Context, path, kind string, md MetaWrite) error {
	if !t.HasExif {
		return nil
	}
	args := []string{"-overwrite_original", "-P", "-q", "-m", "-charset", "filename=utf8", "-charset", "exif=utf8"}
	if md.Taken != nil {
		ts := md.Taken.Format("2006:01:02 15:04:05")
		if kind == "video" {
			args = append(args, "-QuickTime:CreateDate="+ts, "-QuickTime:ModifyDate="+ts, "-QuickTime:MediaCreateDate="+ts, "-QuickTime:TrackCreateDate="+ts)
		} else {
			args = append(args, "-DateTimeOriginal="+ts, "-CreateDate="+ts, "-ModifyDate="+ts)
		}
	}
	if md.Lat != nil && md.Lon != nil {
		if kind == "video" {
			args = append(args, fmt.Sprintf("-Keys:GPSCoordinates=%.6f, %.6f", *md.Lat, *md.Lon))
		} else {
			latRef, lonRef := "N", "E"
			la, lo := *md.Lat, *md.Lon
			if la < 0 {
				latRef, la = "S", -la
			}
			if lo < 0 {
				lonRef, lo = "W", -lo
			}
			args = append(args, fmt.Sprintf("-GPSLatitude=%.8f", la), "-GPSLatitudeRef="+latRef, fmt.Sprintf("-GPSLongitude=%.8f", lo), "-GPSLongitudeRef="+lonRef)
		}
	}
	if kind == "image" {
		if md.Description != "" {
			args = append(args, "-ImageDescription="+md.Description, "-XMP-dc:Description="+md.Description)
		}
		if md.Title != "" {
			args = append(args, "-XMP-dc:Title="+md.Title)
		}
	} else if md.Title != "" {
		args = append(args, "-QuickTime:Title="+md.Title)
	}
	if len(args) <= 9 {
		return nil
	}
	args = append(args, "--", path)
	_, err := t.run(ctx, nil, t.Exiftool, args...)
	return err
}

// StripMetadata removes GPS (or everything) from a file in place.
func (t *Tools) StripMetadata(ctx context.Context, path string, all bool) error {
	if !t.HasExif {
		return ErrToolMissing
	}
	args := []string{"-overwrite_original", "-P", "-q", "-m"}
	if all {
		args = append(args, "-all=")
	} else {
		args = append(args, "-gps:all=", "-xmp:geotag=", "-Keys:GPSCoordinates=")
	}
	args = append(args, "--", path)
	if _, err := t.run(ctx, nil, t.Exiftool, args...); err != nil {
		return err
	}
	// never trust the write: confirm that no location is left in the file
	out, err := t.run(ctx, nil, t.Exiftool, "-s3", "-m", "-GPSLatitude", "-GPSLongitude", "-GPSPosition", "-Composite:GPSLatitude", "--", path)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(out)) > 0 {
		return fmt.Errorf("location data could not be removed from this file")
	}
	return nil
}
