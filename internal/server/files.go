package server

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gallery/internal/media"
	"gallery/internal/store"
)

const immutableCache = "private, max-age=31536000, immutable"

func contentDisposition(kind, name string) string {
	return fmt.Sprintf("%s; filename*=UTF-8''%s", kind, url.PathEscape(name))
}

// serveFile streams a file with Range support, or hands it to nginx via X-Accel-Redirect.
func (s *Server) serveFile(w http.ResponseWriter, r *http.Request, path, mimeType, downloadName string, immutable bool) error {
	h := w.Header()
	h.Set("Content-Type", mimeType)
	if immutable {
		h.Set("Cache-Control", immutableCache)
	} else {
		h.Set("Cache-Control", "private, max-age=300")
	}
	if downloadName != "" {
		h.Set("Content-Disposition", contentDisposition("attachment", downloadName))
	}
	if s.cfg.AccelPrefix != "" {
		rel := s.rel(path)
		parts := strings.Split(rel, "/")
		for i := range parts {
			parts[i] = url.PathEscape(parts[i])
		}
		h.Set("X-Accel-Redirect", s.cfg.AccelPrefix+"/"+strings.Join(parts, "/"))
		w.WriteHeader(200)
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return httpErr(404, "file not found")
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		return httpErr(404, "file not found")
	}
	http.ServeContent(w, r, filepath.Base(path), st.ModTime(), f)
	return nil
}

func derivedMime(p string) string {
	switch filepath.Ext(p) {
	case ".webp":
		return "image/webp"
	case ".jpg":
		return "image/jpeg"
	case ".mp4":
		return "video/mp4"
	}
	return "application/octet-stream"
}

// hVariant serves /media/{id}/{thumb|preview|poster|original|web|live|filmstrip}.
func (s *Server) hVariant(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	m, err := s.st.GetMedia(r.Context(), id)
	if err != nil {
		return httpErr(404, "not found")
	}
	l := s.layout(m.SHA256)
	imm := r.URL.Query().Get("v") != ""
	switch v := r.PathValue("variant"); v {
	case "thumb":
		if p := existing(l.Dir, "thumb"); p != "" {
			return s.serveFile(w, r, p, derivedMime(p), "", imm)
		}
	case "preview":
		base := "preview"
		if m.Kind == "video" {
			base = "poster"
		}
		if p := existing(l.Dir, base); p != "" {
			return s.serveFile(w, r, p, derivedMime(p), "", imm)
		}
	case "original":
		dl := ""
		if r.URL.Query().Get("dl") == "1" {
			dl = m.OrigName
		}
		mt := media.MimeFor(m.Ext)
		if m.Kind == "video" && m.DirectPlay && (m.Ext == "mov" || m.Ext == "m4v") {
			mt = "video/mp4" // h264 in a mov wrapper plays fine in browsers when labelled mp4
		}
		return s.serveFile(w, r, s.origPath(m.SHA256, m.Ext), mt, dl, imm)
	case "web", "live":
		target := m
		if v == "live" {
			if m.LiveVideoID == nil {
				return httpErr(404, "no live video")
			}
			if target, err = s.st.GetMedia(r.Context(), *m.LiveVideoID); err != nil {
				return httpErr(404, "no live video")
			}
		}
		if target.Kind != "video" {
			return httpErr(404, "not a video")
		}
		tl := s.layout(target.SHA256)
		if _, err := os.Stat(tl.Web()); err == nil {
			return s.serveFile(w, r, tl.Web(), "video/mp4", "", imm)
		}
		if target.DirectPlay {
			mt := media.MimeFor(target.Ext)
			if target.Ext == "mov" || target.Ext == "m4v" {
				mt = "video/mp4"
			}
			return s.serveFile(w, r, s.origPath(target.SHA256, target.Ext), mt, "", imm)
		}
		return httpErr(409, "video is still being converted for web playback")
	case "filmstrip":
		if m.Kind != "video" {
			return httpErr(404, "not a video")
		}
		if err := s.ensureFilmstrip(r.Context(), m); err != nil {
			return err
		}
		return s.serveFile(w, r, l.Filmstrip(), "image/jpeg", "", true)
	}
	return httpErr(404, "not available yet")
}

var filmMu sync.Map

func (s *Server) ensureFilmstrip(ctx context.Context, m *store.Media) error {
	l := s.layout(m.SHA256)
	if _, err := os.Stat(l.Filmstrip()); err == nil {
		return nil
	}
	mu, _ := filmMu.LoadOrStore(m.SHA256, &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	defer mu.(*sync.Mutex).Unlock()
	if _, err := os.Stat(l.Filmstrip()); err == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	if err := s.tools.Filmstrip(ctx, s.origPath(m.SHA256, m.Ext), m.Duration, 12, s.tools.IsHDR(ctx, s.origPath(m.SHA256, m.Ext)), l); err != nil {
		return httpErr(500, "could not build filmstrip")
	}
	return nil
}

// hFace serves a cropped face thumbnail.
func (s *Server) hFace(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	f, err := s.st.GetFace(r.Context(), id)
	if err != nil {
		return httpErr(404, "not found")
	}
	m, err := s.st.GetMedia(r.Context(), f.MediaID)
	if err != nil {
		return httpErr(404, "not found")
	}
	l := s.layout(m.SHA256)
	dst := l.Face(f.ID)
	if _, err := os.Stat(dst); err != nil {
		base := "preview"
		if m.Kind == "video" {
			base = "poster"
		}
		src := existing(l.Dir, base)
		if src == "" {
			return httpErr(404, "not ready")
		}
		if err := s.tools.FaceCrop(r.Context(), src, dst, f.X, f.Y, f.W, f.H); err != nil {
			return httpErr(500, "crop failed")
		}
	}
	return s.serveFile(w, r, dst, "image/jpeg", "", true)
}

// hDownload sends one original, optionally with DB metadata embedded or GPS/all metadata stripped.
func (s *Server) hDownload(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	m, err := s.st.GetMedia(r.Context(), id)
	if err != nil {
		return httpErr(404, "not found")
	}
	orig := s.origPath(m.SHA256, m.Ext)
	strip, embed := r.URL.Query().Get("strip"), r.URL.Query().Get("embed") == "1"
	if strip == "" && !embed {
		return s.serveFile(w, r, orig, media.MimeFor(m.Ext), m.OrigName, false)
	}
	if !s.tools.HasExif {
		return httpErr(501, "exiftool is not installed on the server, so metadata cannot be changed")
	}
	tmp, err := s.copyForExport(r.Context(), m, strip, embed)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	f, err := os.Open(tmp)
	if err != nil {
		return err
	}
	defer f.Close()
	st, _ := f.Stat()
	w.Header().Set("Content-Type", media.MimeFor(m.Ext))
	w.Header().Set("Content-Disposition", contentDisposition("attachment", m.OrigName))
	http.ServeContent(w, r, m.OrigName, st.ModTime(), f)
	return nil
}

func (s *Server) copyForExport(ctx context.Context, m *store.Media, strip string, embed bool) (string, error) {
	src, err := os.Open(s.origPath(m.SHA256, m.Ext))
	if err != nil {
		return "", httpErr(404, "file missing")
	}
	defer src.Close()
	if strip == "all" && media.IsRaw(m.Ext) {
		return "", httpErr(400, "removing all metadata from camera RAW files is not supported (RAW needs its core EXIF to open); remove location only, or export a JPEG")
	}
	out, err := os.CreateTemp(filepath.Join(s.cfg.DataDir, "tmp"), "export-*."+m.Ext)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, src); err != nil {
		out.Close()
		os.Remove(out.Name())
		return "", err
	}
	out.Close()
	if strip == "all" || strip == "gps" {
		if err := s.tools.StripMetadata(ctx, out.Name(), strip == "all"); err != nil {
			os.Remove(out.Name())
			logf("strip %s from #%d (%s): %v", strip, m.ID, m.OrigName, err)
			return "", httpErr(422, "metadata could not be removed from "+m.OrigName+"; the file was not exported")
		}
	}
	if embed {
		md := media.MetaWrite{Title: m.Title, Description: m.Description}
		if m.TakenAt != nil {
			t := time.Unix(*m.TakenAt, 0).UTC()
			md.Taken = &t
		}
		if strip == "" {
			md.Lat, md.Lon = m.Lat, m.Lon
		}
		s.tools.WriteMetadata(ctx, out.Name(), m.Kind, md)
	}
	return out.Name(), nil
}

// hZip streams a zip of originals (stored, not compressed) for ?ids=1,2,3 .
func (s *Server) hZip(w http.ResponseWriter, r *http.Request) error {
	ids := dedupeIDs(parseIDList(r.URL.Query().Get("ids")))
	if len(ids) == 0 || len(ids) > 5000 {
		return httpErr(400, "provide 1-5000 ids")
	}
	strip := r.URL.Query().Get("strip")
	ms, err := s.st.GetMedias(r.Context(), ids)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", contentDisposition("attachment", "gallery-"+time.Now().Format("2006-01-02")+".zip"))
	zw := zip.NewWriter(w)
	defer zw.Close()
	used := map[string]int{}
	var skipped []string
	for _, m := range ms {
		name := m.OrigName
		if n := used[strings.ToLower(name)]; n > 0 {
			ext := filepath.Ext(name)
			name = fmt.Sprintf("%s-%d%s", strings.TrimSuffix(name, ext), n+1, ext)
		}
		used[strings.ToLower(m.OrigName)]++
		path := s.origPath(m.SHA256, m.Ext)
		cleanup := func() {}
		if strip != "" {
			tmp, err := s.copyForExport(r.Context(), m, strip, false)
			if err != nil { // never fall back to the unstripped original
				skipped = append(skipped, m.OrigName+" - "+err.Error())
				continue
			}
			path = tmp
			cleanup = func() { os.Remove(tmp) }
		}
		f, err := os.Open(path)
		if err != nil {
			cleanup()
			continue
		}
		hd := &zip.FileHeader{Name: name, Method: zip.Store, Modified: time.Unix(m.SortTS, 0)}
		zf, err := zw.CreateHeader(hd)
		if err == nil {
			_, err = io.Copy(zf, f)
		}
		f.Close()
		cleanup()
		if err != nil {
			return nil // client went away
		}
	}
	if len(skipped) > 0 {
		if zf, err := zw.CreateHeader(&zip.FileHeader{Name: "NOT-EXPORTED.txt", Method: zip.Store, Modified: time.Now()}); err == nil {
			fmt.Fprintf(zf, "These files were left out because the requested metadata removal could not be done safely:\n\n%s\n", strings.Join(skipped, "\n"))
		}
	}
	return nil
}
