package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gallery/internal/media"
	"gallery/internal/store"
)

type uploadParams struct {
	Name    string
	MTime   int64
	Batch   string
	AlbumID int64
	Tags    []string
}

type uploadResult struct {
	Name   string `json:"name"`
	ID     int64  `json:"id,omitempty"`
	Status string `json:"status"` // queued | duplicate | error
	Error  string `json:"error,omitempty"`
	Size   int64  `json:"size,omitempty"`
}

// hUpload streams files straight to disk while hashing them; nothing is buffered in memory.
// Accepts multipart/form-data (one or many files) or a raw body (?name=...).
func (s *Server) hUpload(w http.ResponseWriter, r *http.Request) error {
	u := userFrom(r)
	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxUploadBytes)
	q := r.URL.Query()
	base := uploadParams{Batch: q.Get("batch"), Name: q.Get("name")}
	base.AlbumID, _ = strconv.ParseInt(q.Get("album"), 10, 64)
	base.MTime, _ = strconv.ParseInt(q.Get("mtime"), 10, 64)
	if t := q.Get("tags"); t != "" {
		base.Tags = strings.Split(t, ",")
	}
	if len(base.Batch) > 64 {
		base.Batch = base.Batch[:64]
	}
	if base.AlbumID > 0 {
		if _, err := s.st.GetAlbum(r.Context(), base.AlbumID); err != nil {
			base.AlbumID = 0
		}
	}

	var results []uploadResult
	mt, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if strings.HasPrefix(mt, "multipart/") {
		mr := multipart.NewReader(r.Body, params["boundary"])
		p := base
		for {
			part, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				return uploadErr(err)
			}
			if part.FileName() == "" {
				b, _ := io.ReadAll(io.LimitReader(part, 4096))
				v := strings.TrimSpace(string(b))
				switch part.FormName() {
				case "batch":
					if len(v) <= 64 {
						p.Batch = v
					}
				case "album_id", "album":
					p.AlbumID, _ = strconv.ParseInt(v, 10, 64)
				case "mtime":
					p.MTime, _ = strconv.ParseInt(v, 10, 64)
				case "tags":
					p.Tags = strings.Split(v, ",")
				}
				continue
			}
			p.Name = part.FileName()
			res, err := s.ingestStream(r.Context(), part, p, u.ID)
			if err != nil {
				return uploadErr(err)
			}
			results = append(results, res)
			p.MTime = 0
		}
	} else {
		if base.Name == "" {
			base.Name = r.Header.Get("X-File-Name")
		}
		if base.Name == "" {
			return httpErr(400, "missing ?name= for raw upload")
		}
		res, err := s.ingestStream(r.Context(), r.Body, base, u.ID)
		if err != nil {
			return uploadErr(err)
		}
		results = append(results, res)
	}
	writeJSON(w, 200, map[string]any{"files": results})
	return nil
}

func uploadErr(err error) error {
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		return httpErr(413, "file too large")
	}
	logf("upload: %v", err)
	return httpErr(400, "upload failed: "+err.Error())
}

func (s *Server) ingestStream(ctx context.Context, src io.Reader, p uploadParams, owner int64) (uploadResult, error) {
	name := media.SafeName(p.Name)
	res := uploadResult{Name: name, Status: "error"}
	kind, ok := media.Classify(name)
	if !ok {
		res.Error = "unsupported file type"
		io.Copy(io.Discard, src)
		return res, nil
	}
	ext := media.Ext(name)
	f, err := os.CreateTemp(filepath.Join(s.cfg.DataDir, "tmp"), "up-*.part")
	if err != nil {
		return res, err
	}
	tmp := f.Name()
	done := false
	defer func() {
		if !done {
			f.Close()
			os.Remove(tmp)
		}
	}()
	h := sha256.New()
	head := make([]byte, 4096)
	n, err := io.ReadFull(src, head)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return res, err
	}
	head = head[:n]
	if media.SniffBad(head) {
		res.Error = "file content does not look like media"
		io.Copy(io.Discard, src)
		return res, nil
	}
	w := io.MultiWriter(f, h)
	w.Write(head)
	size, err := io.Copy(w, src)
	if err != nil {
		return res, err
	}
	size += int64(n)
	if size == 0 {
		res.Error = "empty file"
		return res, nil
	}
	if err := f.Sync(); err != nil {
		return res, err
	}
	if err := f.Close(); err != nil {
		return res, err
	}
	sha := hex.EncodeToString(h.Sum(nil))
	done = true // commit takes ownership of tmp
	id, dup, err := s.commit(ctx, tmp, sha, size, name, ext, kind, p, owner, nil)
	if err != nil {
		os.Remove(tmp)
		return res, err
	}
	res.ID, res.Size = id, size
	res.Status = "queued"
	if dup {
		res.Status = "duplicate"
	}
	return res, nil
}

type ingestPayload struct {
	MTime int64 `json:"mtime,omitempty"`
}

// commit moves a finished temp file into content-addressed storage and registers it.
// When tpl is non-nil the new row inherits its metadata (used for edit results).
func (s *Server) commit(ctx context.Context, tmp, sha string, size int64, name, ext, kind string, p uploadParams, owner int64, tpl *store.Media) (int64, bool, error) {
	if tpl == nil {
		if ex, err := s.st.FindBySHA(ctx, sha); err == nil {
			os.Remove(tmp)
			if ex.TrashedAt != nil {
				s.st.Restore(ctx, []int64{ex.ID})
			}
			if p.AlbumID > 0 {
				s.st.AddToAlbum(ctx, p.AlbumID, []int64{ex.ID})
			}
			if len(p.Tags) > 0 {
				s.st.ApplyTags(ctx, []int64{ex.ID}, p.Tags, nil)
			}
			s.broker.Publish("media.updated", ex.Item())
			return ex.ID, true, nil
		}
	}
	dest := s.origPath(sha, ext)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return 0, false, err
	}
	if _, err := os.Stat(dest); err == nil {
		os.Remove(tmp)
	} else {
		// os.CreateTemp makes 0600 files; originals must follow the service umask so that a reverse proxy
		// in the same group (nginx X-Accel-Redirect) can read them
		_ = os.Chmod(tmp, fileMode)
		if err := os.Rename(tmp, dest); err != nil {
			return 0, false, err
		}
	}
	m := &store.Media{SHA256: sha, Kind: kind, Ext: ext, Mime: media.MimeFor(ext), OrigName: name, Size: size,
		BatchID: p.Batch, OwnerID: &owner, Status: "processing", AIStatus: "none"}
	if tpl != nil {
		m.Title, m.Description, m.TakenAt, m.Lat, m.Lon = tpl.Title, tpl.Description, tpl.TakenAt, tpl.Lat, tpl.Lon
		m.Rating, m.Favorite = tpl.Rating, tpl.Favorite
		sid := tpl.ID
		m.SourceID = &sid
	}
	id, err := s.st.InsertMedia(ctx, m)
	if err != nil {
		return 0, false, err
	}
	if p.AlbumID > 0 {
		s.st.AddToAlbum(ctx, p.AlbumID, []int64{id})
	}
	if len(p.Tags) > 0 {
		s.st.ApplyTags(ctx, []int64{id}, p.Tags, nil)
	}
	pl, _ := json.Marshal(ingestPayload{MTime: p.MTime})
	if _, err := s.enqueue(ctx, "ingest", id, string(pl), 0); err != nil {
		return 0, false, err
	}
	s.broker.Publish("media.new", m.Item())
	return id, false, nil
}
