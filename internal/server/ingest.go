package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"gallery/internal/media"
	"gallery/internal/store"
)

var nameDate = regexp.MustCompile(`(?:^|[^0-9])((?:19|20)\d{2})[-_.]?(0[1-9]|1[0-2])[-_.]?(0[1-9]|[12]\d|3[01])(?:[-_ T.at]*([01]\d|2[0-3])[-_.:]?([0-5]\d)[-_.:]?([0-5]\d))?`)

// dateFromName understands IMG_20240101_123456, PXL_20230401_123456789, Screenshot 2024-01-01 at 12.34.56 ...
func dateFromName(name string) *int64 {
	m := nameDate.FindStringSubmatch(name)
	if m == nil {
		return nil
	}
	n := func(i int) int { v, _ := strconv.Atoi(m[i]); return v }
	t := time.Date(n(1), time.Month(n(2)), n(3), n(4), n(5), n(6), 0, time.UTC)
	if t.After(time.Now().AddDate(0, 0, 2)) {
		return nil
	}
	u := t.Unix()
	return &u
}

func (s *Server) runIngest(ctx context.Context, j *store.Job) error {
	m, err := s.st.GetMedia(ctx, j.MediaID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil // deleted while queued
		}
		return err
	}
	var pl ingestPayload
	decode(j.Payload, &pl)
	var info *store.ProcessedInfo
	if m.Kind == "image" {
		info, err = s.ingestImage(ctx, m, pl)
	} else {
		info, err = s.ingestVideo(ctx, m, pl)
	}
	if err != nil {
		return err
	}
	if info.TakenAt == nil {
		info.TakenAt = dateFromName(m.OrigName)
	}
	if info.TakenAt == nil && pl.MTime > 0 {
		t := time.Unix(pl.MTime, 0).UTC()
		if t.Year() > 1990 && t.Before(time.Now().Add(48*time.Hour)) {
			// the browser sends lastModified already shifted to local wall-clock-as-UTC
			u := t.Unix()
			info.TakenAt = &u
		}
	}
	if err := s.st.SetProcessed(ctx, m.ID, info); err != nil {
		return err
	}
	s.pairMu.Lock()
	s.st.SetStatus(ctx, m.ID, "ready", "")
	s.tryPairLive(ctx, m.ID)
	s.pairMu.Unlock()

	if m2, err := s.st.GetMedia(ctx, m.ID); err == nil {
		s.broker.Publish("media.updated", m2.Item())
	}
	if m.Kind == "video" && !info.DirectPlay {
		if _, err := s.enqueue(ctx, "transcode", m.ID, "{}", 0); err != nil {
			return err
		}
	}
	if s.ai.Enabled() {
		s.st.SetAIStatus(ctx, m.ID, "queued")
		s.enqueue(ctx, "ai", m.ID, "{}", -1)
	}
	return nil
}

func (s *Server) ingestImage(ctx context.Context, m *store.Media, pl ingestPayload) (*store.ProcessedInfo, error) {
	orig := s.origPath(m.SHA256, m.Ext)
	l := s.layout(m.SHA256)
	if err := os.MkdirAll(l.Dir, 0o755); err != nil {
		return nil, err
	}
	ex, _ := s.tools.ReadExif(ctx, orig)
	if err := s.tools.ImageDerived(ctx, orig, m.Ext, l); err != nil {
		return nil, err
	}
	pw, ph, _ := s.tools.ImageDims(ctx, l.Preview())
	w, h := 0, 0
	if ex != nil {
		w, h = ex.Width, ex.Height
	}
	if w == 0 || h == 0 {
		w, h, _ = s.tools.ImageDims(ctx, orig)
	}
	if w == 0 || h == 0 {
		w, h = pw, ph
	} else if pw > 0 && ph > 0 {
		// stored dimensions may be pre-rotation; the preview is always upright
		ar, par := float64(w)/float64(h), float64(pw)/float64(ph)
		if (ar > 1.02 && par < 0.98) || (ar < 0.98 && par > 1.02) {
			w, h = h, w
			ar = 1 / ar
		}
		// metadata that disagrees with what we actually render (bogus or thumbnail-sized EXIF
		// dimensions, common in RAW files) must not distort the grid: trust the preview's shape
		if d := ar / par; d < 0.97 || d > 1.03 {
			w, h = pw, ph
		}
	}
	info := &store.ProcessedInfo{Width: w, Height: h, Mime: media.MimeFor(m.Ext)}
	if m.Ext == "gif" || m.Ext == "webp" {
		pages := s.tools.PageCount(ctx, orig)
		switch {
		case pages > 1:
			info.Animated = true
		case pages == 0 && ex != nil && ex.FrameCount > 1:
			info.Animated = true
		case pages == 0 && m.Ext == "gif":
			info.Animated = true
		}
	}
	if ex != nil {
		info.TakenAt = unixPtr(ex.Taken)
		info.Lat, info.Lon = ex.Lat, ex.Lon
		info.Camera = ex.Camera
		info.ExifJSON = ex.JSON()
		info.ContentID = ex.ContentID
	}
	return info, nil
}

func unixPtr(t *time.Time) *int64 {
	if t == nil {
		return nil
	}
	u := t.Unix()
	return &u
}

func (s *Server) ingestVideo(ctx context.Context, m *store.Media, pl ingestPayload) (*store.ProcessedInfo, error) {
	orig := s.origPath(m.SHA256, m.Ext)
	l := s.layout(m.SHA256)
	vi, err := s.tools.ProbeVideo(ctx, orig)
	if err != nil {
		return nil, err
	}
	if err := s.tools.VideoDerived(ctx, orig, vi.Duration, vi.HDR, l); err != nil {
		return nil, fmt.Errorf("poster: %w", err)
	}
	info := &store.ProcessedInfo{Width: vi.Width, Height: vi.Height, Duration: vi.Duration, FPS: vi.FPS, VCodec: vi.VCodec, ACodec: vi.ACodec,
		Container: strings.Split(vi.Container, ",")[0], Mime: media.MimeFor(m.Ext), DirectPlay: media.DirectPlayable(m.Ext, vi),
		TakenAt: unixPtr(vi.Created), Lat: vi.Lat, Lon: vi.Lon, ContentID: vi.ContentID}
	if info.ContentID == "" && s.tools.HasExif {
		if ex, _ := s.tools.ReadExif(ctx, orig); ex != nil {
			info.ContentID = ex.ContentID
			info.ExifJSON = ex.JSON()
			if info.TakenAt == nil {
				info.TakenAt = unixPtr(ex.Taken)
			}
			info.Camera = ex.Camera
		}
	}
	return info, nil
}

// tryPairLive links a still image with its Live Photo video (caller holds pairMu).
func (s *Server) tryPairLive(ctx context.Context, id int64) {
	m, err := s.st.GetMedia(ctx, id)
	if err != nil || m.IsLive || m.LiveOf != nil || m.Hidden {
		return
	}
	c, err := s.st.FindLiveCandidate(ctx, m)
	if err != nil {
		return
	}
	img, vid := m, c
	if m.Kind == "video" {
		img, vid = c, m
	}
	byID := m.ContentID != "" && m.ContentID == c.ContentID
	if !byID && vid.Duration > 6 {
		return
	}
	if err := s.st.PairLive(ctx, img.ID, vid.ID); err != nil {
		logf("pair live: %v", err)
		return
	}
	if i2, err := s.st.GetMedia(ctx, img.ID); err == nil {
		s.broker.Publish("media.updated", i2.Item())
	}
	s.broker.Publish("purged", map[string]any{"ids": []int64{vid.ID}, "hidden": true})
}

func (s *Server) runTranscode(ctx context.Context, j *store.Job) error {
	m, err := s.st.GetMedia(ctx, j.MediaID)
	if err != nil {
		return nil
	}
	orig := s.origPath(m.SHA256, m.Ext)
	vi, err := s.tools.ProbeVideo(ctx, orig)
	if err != nil {
		return err
	}
	l := s.layout(m.SHA256)
	if err := s.tools.TranscodeWeb(ctx, orig, l.Web(), vi, s.progressFn(j)); err != nil {
		return err
	}
	s.st.SetHasWeb(ctx, m.ID, true)
	// duplicates sharing the same file also gain the web copy
	s.st.DB.ExecContext(ctx, `UPDATE media SET has_web=1 WHERE sha256=?`, m.SHA256)
	if m2, err := s.st.GetMedia(ctx, m.ID); err == nil {
		s.broker.Publish("media.updated", m2.Item())
	}
	return nil
}

// ---- AI --------------------------------------------------------------------

func (s *Server) runAI(ctx context.Context, j *store.Job) error {
	m, err := s.st.GetMedia(ctx, j.MediaID)
	if err != nil {
		return nil
	}
	l := s.layout(m.SHA256)
	var src string
	if m.Kind == "image" {
		src = existing(l.Dir, "preview")
	} else {
		src = existing(l.Dir, "poster")
	}
	if src == "" {
		return fmt.Errorf("no preview image for ai")
	}
	tasks := []string{"tags", "embed", "faces"}
	if m.Kind == "image" {
		tasks = append(tasks, "ocr")
	}
	res, err := s.ai.Analyze(ctx, s.rel(src), tasks)
	if err != nil {
		return err
	}
	if len(res.Tags) > 0 || contains(res.Ran, "tags") {
		tags := map[string]float64{}
		for _, t := range res.Tags {
			tags[t.Name] = t.Score
		}
		if err := s.st.SetAITags(ctx, m.ID, tags); err != nil {
			return err
		}
	}
	if len(res.Embedding) > 0 {
		if err := s.st.SaveEmbedding(ctx, m.ID, res.Model, res.Embedding); err != nil {
			return err
		}
		s.emb.set(m.ID, res.Embedding)
	}
	if contains(res.Ran, "faces") {
		var faces []store.NewFace
		for _, f := range res.Faces {
			faces = append(faces, store.NewFace{X: f.Box[0], Y: f.Box[1], W: f.Box[2], H: f.Box[3], Score: f.Score, Embedding: f.Embedding})
		}
		if err := s.st.ReplaceFaces(ctx, m.ID, faces, s.cfg.AIFaceThreshold); err != nil {
			return err
		}
	}
	if contains(res.Ran, "ocr") {
		if t := strings.TrimSpace(res.OCR); len(t) >= 4 {
			s.st.SetOCR(ctx, m.ID, t)
		}
	}
	s.st.SetAIStatus(ctx, m.ID, "done")
	s.broker.Publish("media.ai", map[string]any{"id": m.ID})
	return nil
}

func contains(a []string, s string) bool {
	for _, x := range a {
		if x == s {
			return true
		}
	}
	return false
}

// ---- edit ------------------------------------------------------------------

type editPayload struct {
	Ops    media.EditOps `json:"ops"`
	SaveAs string        `json:"save_as"` // copy | replace
	Format string        `json:"format"`  // jpg | png | webp (images)
}

func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), n, err
}

func (s *Server) runEdit(ctx context.Context, j *store.Job) error {
	var pl editPayload
	if err := decode(j.Payload, &pl); err != nil {
		return err
	}
	src, err := s.st.GetMedia(ctx, j.MediaID)
	if err != nil {
		return nil
	}
	ops := &pl.Ops
	if err := ops.Validate(); err != nil {
		return err
	}
	orig := s.origPath(src.SHA256, src.Ext)
	tmpDir := filepath.Join(s.cfg.DataDir, "tmp")
	var out, outExt string
	if src.Kind == "image" {
		outExt = pl.Format
		switch outExt {
		case "jpg", "png", "webp":
		default:
			switch src.Ext {
			case "png":
				outExt = "png"
			case "webp":
				outExt = "webp"
			default:
				outExt = "jpg"
			}
		}
		out = filepath.Join(tmpDir, fmt.Sprintf("edit-%d.%s", j.ID, outExt))
		if err := s.tools.RenderImage(ctx, orig, src.Ext, out, outExt, ops, 0, false); err != nil {
			return err
		}
	} else {
		vi, err := s.tools.ProbeVideo(ctx, orig)
		if err != nil {
			return err
		}
		outExt = "mp4"
		if ops.FastTrim && !ops.HasVisual() && (src.Ext == "mkv" || src.Ext == "webm" || src.Ext == "mov") {
			outExt = src.Ext
		}
		out = filepath.Join(tmpDir, fmt.Sprintf("edit-%d.%s", j.ID, outExt))
		if err := s.tools.RenderVideo(ctx, orig, out, vi, ops, s.progressFn(j)); err != nil {
			return err
		}
	}
	defer os.Remove(out)
	md := media.MetaWrite{Title: src.Title, Description: src.Description, Lat: src.Lat, Lon: src.Lon}
	if src.TakenAt != nil {
		t := time.Unix(*src.TakenAt, 0).UTC()
		md.Taken = &t
	}
	s.tools.WriteMetadata(ctx, out, src.Kind, md) // best effort
	sha, size, err := hashFile(out)
	if err != nil {
		return err
	}
	base := strings.TrimSuffix(src.OrigName, "."+src.Ext)
	name := base + "-edited." + outExt
	id, _, err := s.commit(ctx, out, sha, size, name, outExt, src.Kind, uploadParams{}, derefInt(src.OwnerID), src)
	if err != nil {
		return err
	}
	if err := s.st.CopyTagsAlbums(ctx, src.ID, id); err != nil {
		return err
	}
	s.setResult(j.ID, id)
	if pl.SaveAs == "replace" {
		s.st.Trash(ctx, []int64{src.ID})
		s.broker.Publish("media.trashed", map[string]any{"ids": []int64{src.ID}})
	}
	return nil
}

func derefInt(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

var _ = math.Pi
var _ = json.Marshal
