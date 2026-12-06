package server

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"time"

	"net/http"

	"gallery/internal/media"
	"gallery/internal/store"
)

func (s *Server) hListMedia(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	p := store.ListParams{View: q.Get("view"), Kind: q.Get("kind"), Q: q.Get("q"), Sort: q.Get("sort"), Dir: q.Get("dir"),
		Limit: queryInt(r, "limit", 200), Offset: queryInt(r, "offset", 0)}
	p.AlbumID, _ = queryInt64(r, "album")
	p.PersonID, _ = queryInt64(r, "person")
	p.TagIDs = parseIDList(q.Get("tag"))
	if v, ok := queryInt64(r, "from"); ok {
		p.From = &v
	}
	if v, ok := queryInt64(r, "to"); ok {
		p.To = &v
	}
	items, total, err := s.st.ListMedia(r.Context(), p)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"items": items, "total": total, "offset": p.Offset})
	return nil
}

// hItems returns slim items for explicit ids (any state), used to refresh grid cells.
func (s *Server) hItems(w http.ResponseWriter, r *http.Request) error {
	ids := dedupeIDs(parseIDList(r.URL.Query().Get("ids")))
	if len(ids) > 500 {
		ids = ids[:500]
	}
	ms, err := s.st.GetMedias(r.Context(), ids)
	if err != nil {
		return err
	}
	items := make([]store.Item, 0, len(ms))
	for _, m := range ms {
		items = append(items, m.Item())
	}
	writeJSON(w, 200, map[string]any{"items": items})
	return nil
}

type mediaDetail struct {
	*store.Media
	Exif      json.RawMessage  `json:"exif,omitempty"`
	Tags      []store.MediaTag `json:"tags"`
	Albums    []store.Album    `json:"albums"`
	Faces     []store.Face     `json:"faces"`
	Versions  []store.Item     `json:"versions"`
	Web       bool             `json:"web"`
	Animated2 bool             `json:"-"`
}

func (s *Server) detail(ctx context.Context, m *store.Media) (*mediaDetail, error) {
	d := &mediaDetail{Media: m, Web: m.Kind == "image" || m.DirectPlay || m.HasWeb}
	if m.ExifJSON != "" {
		d.Exif = json.RawMessage(m.ExifJSON)
	}
	var err error
	if d.Tags, err = s.st.TagsOfMedia(ctx, m.ID); err != nil {
		return nil, err
	}
	if d.Albums, err = s.st.AlbumsOfMedia(ctx, m.ID); err != nil {
		return nil, err
	}
	if d.Faces, err = s.st.FacesOfMedia(ctx, m.ID); err != nil {
		return nil, err
	}
	rows, err := s.st.DB.QueryContext(ctx, `SELECT id FROM media WHERE source_id=? AND trashed_at IS NULL AND hidden=0 ORDER BY id`, m.ID)
	if err == nil {
		var ids []int64
		for rows.Next() {
			var id int64
			rows.Scan(&id)
			ids = append(ids, id)
		}
		rows.Close()
		d.Versions, _ = s.st.ItemsByIDs(ctx, ids)
	}
	return d, nil
}

func (s *Server) hGetMedia(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	m, err := s.st.GetMedia(r.Context(), id)
	if err != nil {
		return httpErr(404, "not found")
	}
	d, err := s.detail(r.Context(), m)
	if err != nil {
		return err
	}
	writeJSON(w, 200, d)
	return nil
}

func (s *Server) hPatchMedia(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var p store.MetaPatch
	if err := readJSON(r, &p); err != nil {
		return err
	}
	if err := s.st.PatchMeta(r.Context(), []int64{id}, p, ""); err != nil {
		return err
	}
	m, err := s.st.GetMedia(r.Context(), id)
	if err != nil {
		return httpErr(404, "not found")
	}
	s.broker.Publish("media.updated", m.Item())
	d, err := s.detail(r.Context(), m)
	if err != nil {
		return err
	}
	writeJSON(w, 200, d)
	return nil
}

func (s *Server) hMediaTags(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct{ Add, Remove []string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := s.st.ApplyTags(r.Context(), []int64{id}, in.Add, in.Remove); err != nil {
		return err
	}
	tags, err := s.st.TagsOfMedia(r.Context(), id)
	if err != nil {
		return err
	}
	s.broker.Publish("batch", map[string]any{"action": "tag", "ids": []int64{id}})
	writeJSON(w, 200, map[string]any{"tags": tags})
	return nil
}

// ---- edit -----------------------------------------------------------------------

type editReq struct {
	Ops    media.EditOps `json:"ops"`
	SaveAs string        `json:"save_as"`
	Format string        `json:"format"`
	At     float64       `json:"at"`
}

func (s *Server) queueEdit(ctx context.Context, m *store.Media, req *editReq) (int64, error) {
	if m.Status != "ready" {
		return 0, httpErr(409, "item is still processing")
	}
	if m.Kind == "image" && m.Animated {
		return 0, httpErr(400, "animated images cannot be edited")
	}
	if !s.tools.HasFFmpeg {
		return 0, httpErr(503, "ffmpeg is not installed")
	}
	if err := req.Ops.Validate(); err != nil {
		return 0, httpErr(400, err.Error())
	}
	if !req.Ops.HasAny(m.Kind == "video") {
		return 0, httpErr(400, "no edits to apply")
	}
	if m.Kind == "video" {
		if t := req.Ops.Trim; t != nil && m.Duration > 0 && t.Start >= m.Duration {
			return 0, httpErr(400, "trim start is past the end of the video")
		}
	}
	if req.SaveAs != "replace" || media.IsRaw(m.Ext) {
		req.SaveAs = "copy" // a RAW original is never replaced by the developed JPEG
	}
	pl, _ := json.Marshal(editPayload{Ops: req.Ops, SaveAs: req.SaveAs, Format: req.Format})
	return s.enqueue(ctx, "edit", m.ID, string(pl), 5)
}

func (s *Server) hEdit(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var req editReq
	if err := readJSON(r, &req); err != nil {
		return err
	}
	m, err := s.st.GetMedia(r.Context(), id)
	if err != nil {
		return httpErr(404, "not found")
	}
	jid, err := s.queueEdit(r.Context(), m, &req)
	if err != nil {
		return err
	}
	s.broker.Publish("job", jobEvent{ID: jid, Type: "edit", MediaID: id, Status: "queued"})
	writeJSON(w, 202, map[string]any{"job_id": jid})
	return nil
}

// hEditPreview renders an accurate (ffmpeg) preview frame of the pending edits, without cropping/trimming.
func (s *Server) hEditPreview(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var req editReq
	if err := readJSON(r, &req); err != nil {
		return err
	}
	if err := req.Ops.Validate(); err != nil {
		return httpErr(400, err.Error())
	}
	m, err := s.st.GetMedia(r.Context(), id)
	if err != nil || m.Status != "ready" {
		return httpErr(404, "not found")
	}
	select {
	case s.previewSem <- struct{}{}:
		defer func() { <-s.previewSem }()
	case <-r.Context().Done():
		return nil
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	var b []byte
	if m.Kind == "image" {
		src := existing(s.layout(m.SHA256).Dir, "preview")
		if src == "" {
			return httpErr(404, "preview not ready")
		}
		b, err = s.tools.RenderImageBytes(ctx, src, &req.Ops, 1280, true)
	} else {
		at := req.At
		if at < 0 || (m.Duration > 0 && at > m.Duration) {
			at = 0
		}
		vsrc := s.origPath(m.SHA256, m.Ext)
		b, err = s.tools.RenderVideoFrame(ctx, vsrc, at, &req.Ops, 1280, true, s.tools.IsHDR(ctx, vsrc))
	}
	if err != nil || len(b) == 0 {
		return httpErr(500, "preview failed")
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b)
	return nil
}

// ---- batch ------------------------------------------------------------------

type batchReq struct {
	IDs       []int64          `json:"ids"`
	Action    string           `json:"action"`
	AlbumID   int64            `json:"album_id"`
	FromAlbum int64            `json:"from_album"`
	ToAlbum   int64            `json:"to_album"`
	Value     *bool            `json:"value"`
	Add       []string         `json:"add"`
	Remove    []string         `json:"remove"`
	Meta      *store.MetaPatch `json:"meta"`
	TitleTpl  string           `json:"title_template"`
	Edit      *editReq         `json:"edit"`
	Order     bool             `json:"keep_order"`
}

func (s *Server) hBatch(w http.ResponseWriter, r *http.Request) error {
	var b batchReq
	if err := readJSON(r, &b); err != nil {
		return err
	}
	b.IDs = dedupeIDs(b.IDs)
	if len(b.IDs) == 0 {
		return httpErr(400, "no items selected")
	}
	if len(b.IDs) > 5000 {
		return httpErr(400, "too many items (max 5000)")
	}
	ctx := r.Context()
	res := map[string]any{"ok": true, "affected": len(b.IDs)}
	evt := map[string]any{"action": b.Action, "ids": b.IDs}
	switch b.Action {
	case "delete":
		if err := s.st.Trash(ctx, b.IDs); err != nil {
			return err
		}
	case "restore":
		if err := s.st.Restore(ctx, b.IDs); err != nil {
			return err
		}
	case "purge":
		if err := s.purge(ctx, b.IDs); err != nil {
			return err
		}
	case "favorite":
		v := b.Value == nil || *b.Value
		if err := s.st.PatchMeta(ctx, b.IDs, store.MetaPatch{Favorite: &v}, ""); err != nil {
			return err
		}
	case "add_to_album", "move":
		to := b.AlbumID
		if b.Action == "move" {
			to = b.ToAlbum
		}
		if to <= 0 {
			return httpErr(400, "album_id required")
		}
		if _, err := s.st.GetAlbum(ctx, to); err != nil {
			return httpErr(404, "album not found")
		}
		if b.Action == "move" {
			if err := s.st.MoveBetweenAlbums(ctx, b.FromAlbum, to, b.IDs); err != nil {
				return err
			}
			evt["from_album"] = b.FromAlbum
		} else if _, err := s.st.AddToAlbum(ctx, to, b.IDs); err != nil {
			return err
		}
		evt["album_id"] = to
	case "remove_from_album":
		if b.AlbumID <= 0 {
			return httpErr(400, "album_id required")
		}
		if err := s.st.RemoveFromAlbum(ctx, b.AlbumID, b.IDs); err != nil {
			return err
		}
		evt["album_id"] = b.AlbumID
	case "duplicate":
		ids, err := s.st.Duplicate(ctx, b.IDs)
		if err != nil {
			return err
		}
		res["ids"], res["affected"] = ids, len(ids)
		evt["new_ids"] = ids
	case "tag":
		if err := s.st.ApplyTags(ctx, b.IDs, b.Add, b.Remove); err != nil {
			return err
		}
	case "metadata":
		if b.Meta == nil && b.TitleTpl == "" {
			return httpErr(400, "no metadata supplied")
		}
		p := store.MetaPatch{}
		if b.Meta != nil {
			p = *b.Meta
		}
		if err := s.st.PatchMeta(ctx, b.IDs, p, b.TitleTpl); err != nil {
			return err
		}
	case "edit":
		if b.Edit == nil {
			return httpErr(400, "edit recipe required")
		}
		if len(b.IDs) > 500 {
			return httpErr(400, "batch edit is limited to 500 items at a time")
		}
		ms, err := s.st.GetMedias(ctx, b.IDs)
		if err != nil {
			return err
		}
		var jobs []int64
		var skipped []string
		for _, m := range ms {
			req := *b.Edit
			ops := req.Ops
			if ops.Crop != nil { // keep crop shared across items (normalised coords)
				c := *ops.Crop
				ops.Crop = &c
			}
			req.Ops = ops
			if m.Kind == "image" && req.Ops.Trim != nil {
				req.Ops.Trim = nil
			}
			jid, err := s.queueEdit(ctx, m, &req)
			if err != nil {
				skipped = append(skipped, m.OrigName+": "+err.Error())
				continue
			}
			jobs = append(jobs, jid)
		}
		res["jobs"], res["skipped"], res["affected"] = jobs, skipped, len(jobs)
	case "reprocess":
		ms, err := s.st.GetMedias(ctx, b.IDs)
		if err != nil {
			return err
		}
		for _, m := range ms {
			os.RemoveAll(s.layout(m.SHA256).Dir)
			s.st.SetStatus(ctx, m.ID, "processing", "")
			s.enqueue(ctx, "ingest", m.ID, "{}", 1)
		}
	case "ai":
		if !s.ai.Enabled() {
			return httpErr(503, "AI service is not configured")
		}
		for _, id := range b.IDs {
			s.st.SetAIStatus(ctx, id, "queued")
			s.enqueue(ctx, "ai", id, "{}", -1)
		}
	default:
		return httpErr(400, "unknown action")
	}
	s.broker.Publish("batch", evt)
	writeJSON(w, 200, res)
	return nil
}

func (s *Server) hEmptyTrash(w http.ResponseWriter, r *http.Request) error {
	ids, err := s.st.TrashedIDs(r.Context())
	if err != nil {
		return err
	}
	if len(ids) > 0 {
		if err := s.purge(r.Context(), ids); err != nil {
			return err
		}
	}
	writeJSON(w, 200, map[string]any{"ok": true, "affected": len(ids)})
	return nil
}

// ---- search --------------------------------------------------------------------

func (s *Server) hSearch(w http.ResponseWriter, r *http.Request) error {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	mode := r.URL.Query().Get("mode")
	if mode == "" {
		mode = "hybrid"
	}
	limit, offset := queryInt(r, "limit", 200), queryInt(r, "offset", 0)
	if limit > 500 {
		limit = 500
	}
	if q == "" {
		writeJSON(w, 200, map[string]any{"items": []store.Item{}, "total": 0})
		return nil
	}
	ctx := r.Context()
	var ids []int64
	seen := map[int64]bool{}
	semanticOK := true
	if mode == "text" || mode == "hybrid" {
		textIDs, err := s.st.FTSIDs(ctx, q, 2000)
		if err != nil {
			return err
		}
		for _, id := range textIDs {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if mode == "semantic" || mode == "hybrid" {
		if !s.ai.Enabled() {
			semanticOK = false
		} else if vec, err := s.ai.EmbedText(ctx, q); err != nil {
			logf("semantic search: %v", err)
			semanticOK = false
		} else {
			hits := s.emb.search(vec, 600)
			if len(hits) > 0 {
				best := hits[0].Score
				for _, h := range hits {
					if h.Score < s.cfg.SemanticMin || h.Score < best*0.8 {
						break
					}
					if !seen[h.ID] {
						seen[h.ID] = true
						ids = append(ids, h.ID)
					}
				}
			}
		}
	}
	items, err := s.st.ItemsByIDs(ctx, ids)
	if err != nil {
		return err
	}
	total := len(items)
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	writeJSON(w, 200, map[string]any{"items": items[offset:end], "total": total, "offset": offset, "semantic": semanticOK})
	return nil
}

func (s *Server) hSimilar(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	vec, err := s.st.GetEmbedding(r.Context(), id)
	if err != nil {
		writeJSON(w, 200, map[string]any{"items": []store.Item{}})
		return nil
	}
	hits := s.emb.search(vec, 61)
	var ids []int64
	for _, h := range hits {
		if h.ID != id {
			ids = append(ids, h.ID)
		}
	}
	items, err := s.st.ItemsByIDs(r.Context(), ids)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"items": items})
	return nil
}
