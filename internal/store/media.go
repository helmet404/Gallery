package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

var ErrNotFound = errors.New("not found")

// Media is a full media row.
type Media struct {
	ID          int64    `json:"id"`
	SHA256      string   `json:"sha256"`
	Kind        string   `json:"kind"`
	Ext         string   `json:"ext"`
	Mime        string   `json:"mime"`
	OrigName    string   `json:"name"`
	Size        int64    `json:"size"`
	Width       int      `json:"w"`
	Height      int      `json:"h"`
	Duration    float64  `json:"duration"`
	FPS         float64  `json:"fps"`
	VCodec      string   `json:"vcodec"`
	ACodec      string   `json:"acodec"`
	Container   string   `json:"container"`
	Animated    bool     `json:"animated"`
	DirectPlay  bool     `json:"direct_play"`
	HasWeb      bool     `json:"has_web"`
	IsLive      bool     `json:"live"`
	LiveVideoID *int64   `json:"live_video_id,omitempty"`
	LiveOf      *int64   `json:"-"`
	Hidden      bool     `json:"-"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	TakenAt     *int64   `json:"taken_at"`
	SortTS      int64    `json:"taken"`
	CreatedAt   int64    `json:"added"`
	UpdatedAt   int64    `json:"v"`
	Lat         *float64 `json:"lat"`
	Lon         *float64 `json:"lon"`
	Camera      string   `json:"camera"`
	Rating      int      `json:"rating"`
	Favorite    bool     `json:"fav"`
	ExifJSON    string   `json:"-"`
	Status      string   `json:"status"`
	Error       string   `json:"error,omitempty"`
	SourceID    *int64   `json:"source_id,omitempty"`
	TrashedAt   *int64   `json:"trashed_at,omitempty"`
	BatchID     string   `json:"-"`
	ContentID   string   `json:"-"`
	OCRText     string   `json:"ocr,omitempty"`
	AIStatus    string   `json:"ai_status"`
	OwnerID     *int64   `json:"-"`
}

const mediaCols = `m.id, m.sha256, m.kind, m.ext, m.mime, m.orig_name, m.size, m.width, m.height, m.duration, m.fps,
 m.vcodec, m.acodec, m.container, m.animated, m.direct_play, m.has_web, m.is_live, m.live_video_id, m.live_of, m.hidden,
 m.title, m.description, m.taken_at, m.sort_ts, m.created_at, m.updated_at, m.lat, m.lon, m.camera, m.rating, m.favorite,
 m.exif_json, m.status, m.error, m.source_id, m.trashed_at, m.batch_id, m.content_id, m.ocr_text, m.ai_status, m.owner_id`

type scanner interface{ Scan(dest ...any) error }

func scanMedia(r scanner) (*Media, error) {
	var m Media
	var an, dp, hw, il, hid, fav int
	err := r.Scan(&m.ID, &m.SHA256, &m.Kind, &m.Ext, &m.Mime, &m.OrigName, &m.Size, &m.Width, &m.Height, &m.Duration, &m.FPS,
		&m.VCodec, &m.ACodec, &m.Container, &an, &dp, &hw, &il, &m.LiveVideoID, &m.LiveOf, &hid,
		&m.Title, &m.Description, &m.TakenAt, &m.SortTS, &m.CreatedAt, &m.UpdatedAt, &m.Lat, &m.Lon, &m.Camera, &m.Rating, &fav,
		&m.ExifJSON, &m.Status, &m.Error, &m.SourceID, &m.TrashedAt, &m.BatchID, &m.ContentID, &m.OCRText, &m.AIStatus, &m.OwnerID)
	if err != nil {
		return nil, err
	}
	m.Animated, m.DirectPlay, m.HasWeb, m.IsLive, m.Hidden, m.Favorite = an == 1, dp == 1, hw == 1, il == 1, hid == 1, fav == 1
	return &m, nil
}

// Item is the slim representation used in grids.
type Item struct {
	ID       int64   `json:"id"`
	Kind     string  `json:"kind"`
	W        int     `json:"w"`
	H        int     `json:"h"`
	Duration float64 `json:"duration,omitempty"`
	Status   string  `json:"status"`
	Fav      bool    `json:"fav,omitempty"`
	Live     bool    `json:"live,omitempty"`
	Animated bool    `json:"animated,omitempty"`
	Ext      string  `json:"ext,omitempty"`
	Taken    int64   `json:"taken"`
	Added    int64   `json:"added"`
	Name     string  `json:"name"`
	Title    string  `json:"title,omitempty"`
	Size     int64   `json:"size"`
	V        int64   `json:"v"`
	Rating   int     `json:"rating,omitempty"`
	Web      bool    `json:"web"` // video can be played in a browser now
	Trashed  bool    `json:"trashed,omitempty"`
}

func (m *Media) Item() Item {
	return Item{ID: m.ID, Kind: m.Kind, W: m.Width, H: m.Height, Duration: m.Duration, Status: m.Status, Fav: m.Favorite,
		Live: m.IsLive, Animated: m.Animated, Ext: m.Ext, Taken: m.SortTS, Added: m.CreatedAt, Name: m.OrigName, Title: m.Title, Size: m.Size,
		V: m.UpdatedAt, Rating: m.Rating, Web: m.Kind == "image" || m.DirectPlay || m.HasWeb, Trashed: m.TrashedAt != nil}
}

func (s *Store) InsertMedia(ctx context.Context, m *Media) (int64, error) {
	t := now()
	m.CreatedAt, m.UpdatedAt = t, t
	if m.TakenAt != nil {
		m.SortTS = *m.TakenAt
	} else {
		m.SortTS = t
	}
	if m.Status == "" {
		m.Status = "processing"
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO media (sha256,kind,ext,mime,orig_name,size,width,height,duration,fps,vcodec,acodec,container,animated,direct_play,has_web,
		is_live,hidden,title,description,taken_at,sort_ts,created_at,updated_at,lat,lon,camera,rating,favorite,exif_json,status,error,source_id,batch_id,content_id,ocr_text,ai_status,owner_id)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		m.SHA256, m.Kind, m.Ext, m.Mime, m.OrigName, m.Size, m.Width, m.Height, m.Duration, m.FPS, m.VCodec, m.ACodec, m.Container,
		b2i(m.Animated), b2i(m.DirectPlay), b2i(m.HasWeb), b2i(m.IsLive), b2i(m.Hidden), m.Title, m.Description, m.TakenAt, m.SortTS, m.CreatedAt, m.UpdatedAt,
		m.Lat, m.Lon, m.Camera, m.Rating, b2i(m.Favorite), m.ExifJSON, m.Status, m.Error, m.SourceID, m.BatchID, m.ContentID, m.OCRText, m.AIStatus, m.OwnerID)
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	m.ID = id
	_ = s.ReindexFTS(ctx, s.DB, id)
	return id, nil
}

func (s *Store) GetMedia(ctx context.Context, id int64) (*Media, error) {
	m, err := scanMedia(s.DB.QueryRowContext(ctx, `SELECT `+mediaCols+` FROM media m WHERE m.id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return m, err
}

func (s *Store) GetMedias(ctx context.Context, ids []int64) ([]*Media, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+mediaCols+` FROM media m WHERE m.id IN (`+placeholders(len(ids))+`)`, idArgs(ids)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byID := map[int64]*Media{}
	for rows.Next() {
		m, err := scanMedia(rows)
		if err != nil {
			return nil, err
		}
		byID[m.ID] = m
	}
	out := make([]*Media, 0, len(ids))
	for _, id := range ids { // preserve caller order
		if m, ok := byID[id]; ok {
			out = append(out, m)
		}
	}
	return out, rows.Err()
}

// FindBySHA returns an existing non-hidden-state media row with the same content hash.
func (s *Store) FindBySHA(ctx context.Context, sha string) (*Media, error) {
	m, err := scanMedia(s.DB.QueryRowContext(ctx, `SELECT `+mediaCols+` FROM media m WHERE m.sha256=? ORDER BY (m.trashed_at IS NOT NULL), m.id LIMIT 1`, sha))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return m, err
}

// ProcessedInfo is what the ingest worker learns about a file.
type ProcessedInfo struct {
	Width, Height                   int
	Duration, FPS                   float64
	VCodec, ACodec, Container, Mime string
	Animated, DirectPlay            bool
	TakenAt                         *int64
	Lat, Lon                        *float64
	Camera                          string
	ExifJSON                        string
	ContentID                       string
}

func (s *Store) SetProcessed(ctx context.Context, id int64, p *ProcessedInfo) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE media SET width=?, height=?, duration=?, fps=?, vcodec=?, acodec=?, container=?, mime=?, animated=?, direct_play=?,
		taken_at=COALESCE(taken_at, ?), lat=COALESCE(lat, ?), lon=COALESCE(lon, ?), camera=?, exif_json=?, content_id=?, updated_at=?
		WHERE id=?`, p.Width, p.Height, p.Duration, p.FPS, p.VCodec, p.ACodec, p.Container, p.Mime, b2i(p.Animated), b2i(p.DirectPlay),
		p.TakenAt, p.Lat, p.Lon, p.Camera, p.ExifJSON, p.ContentID, now(), id)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE media SET sort_ts=COALESCE(taken_at, created_at) WHERE id=?`, id)
	return err
}

func (s *Store) SetStatus(ctx context.Context, id int64, status, errMsg string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE media SET status=?, error=?, updated_at=? WHERE id=?`, status, errMsg, now(), id)
	return err
}

func (s *Store) SetHasWeb(ctx context.Context, id int64, v bool) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE media SET has_web=?, updated_at=? WHERE id=?`, b2i(v), now(), id)
	return err
}

func (s *Store) SetAIStatus(ctx context.Context, id int64, st string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE media SET ai_status=? WHERE id=?`, st, id)
	return err
}

func (s *Store) SetOCR(ctx context.Context, id int64, text string) error {
	if _, err := s.DB.ExecContext(ctx, `UPDATE media SET ocr_text=? WHERE id=?`, text, id); err != nil {
		return err
	}
	return s.ReindexFTS(ctx, s.DB, id)
}

// MetaPatch describes user-editable metadata. Pointer fields are optional; the
// Set* flags allow explicitly clearing nullable values.
type MetaPatch struct {
	Title       *string  `json:"title"`
	Description *string  `json:"description"`
	TakenAt     *int64   `json:"taken_at"`
	ClearTaken  bool     `json:"clear_taken_at"`
	ShiftSecs   *int64   `json:"shift_seconds"` // batch: shift taken time
	Lat         *float64 `json:"lat"`
	Lon         *float64 `json:"lon"`
	ClearGPS    bool     `json:"clear_gps"`
	Rating      *int     `json:"rating"`
	Favorite    *bool    `json:"favorite"`
}

func (s *Store) PatchMeta(ctx context.Context, ids []int64, p MetaPatch, titleTpl string) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		for i, id := range ids {
			sets := []string{"updated_at=?"}
			args := []any{now()}
			add := func(col string, v any) { sets = append(sets, col+"=?"); args = append(args, v) }
			if titleTpl != "" {
				add("title", strings.NewReplacer("{n}", fmt.Sprint(i+1), "{nn}", fmt.Sprintf("%02d", i+1), "{nnn}", fmt.Sprintf("%03d", i+1)).Replace(titleTpl))
			} else if p.Title != nil {
				add("title", strings.TrimSpace(*p.Title))
			}
			if p.Description != nil {
				add("description", strings.TrimSpace(*p.Description))
			}
			if p.ClearTaken {
				sets = append(sets, "taken_at=NULL", "sort_ts=created_at")
			} else if p.TakenAt != nil {
				add("taken_at", *p.TakenAt)
				add("sort_ts", *p.TakenAt)
			} else if p.ShiftSecs != nil && *p.ShiftSecs != 0 {
				sets = append(sets, "taken_at=COALESCE(taken_at, created_at)+?", "sort_ts=COALESCE(taken_at, created_at)+?")
				args = append(args, *p.ShiftSecs, *p.ShiftSecs)
			}
			if p.ClearGPS {
				sets = append(sets, "lat=NULL", "lon=NULL")
			} else if p.Lat != nil && p.Lon != nil {
				add("lat", *p.Lat)
				add("lon", *p.Lon)
			}
			if p.Rating != nil {
				r := *p.Rating
				if r < 0 {
					r = 0
				}
				if r > 5 {
					r = 5
				}
				add("rating", r)
			}
			if p.Favorite != nil {
				add("favorite", b2i(*p.Favorite))
			}
			args = append(args, id)
			if _, err := tx.ExecContext(ctx, `UPDATE media SET `+strings.Join(sets, ", ")+` WHERE id=?`, args...); err != nil {
				return err
			}
			if err := s.ReindexFTS(ctx, tx, id); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) ReindexFTS(ctx context.Context, q execer, id int64) error {
	if _, err := q.ExecContext(ctx, `DELETE FROM media_fts WHERE rowid=?`, id); err != nil {
		return err
	}
	_, err := q.ExecContext(ctx, `INSERT INTO media_fts(rowid,title,description,name,tags,ocr)
		SELECT m.id, m.title, m.description, m.orig_name,
		 COALESCE((SELECT group_concat(t.name,' ') FROM media_tags mt JOIN tags t ON t.id=mt.tag_id WHERE mt.media_id=m.id),''), m.ocr_text
		FROM media m WHERE m.id=?`, id)
	return err
}

// ---- trash / delete -------------------------------------------------------

func (s *Store) Trash(ctx context.Context, ids []int64) error {
	return s.setTrashed(ctx, ids, true)
}
func (s *Store) Restore(ctx context.Context, ids []int64) error {
	return s.setTrashed(ctx, ids, false)
}

func (s *Store) setTrashed(ctx context.Context, ids []int64, trashed bool) error {
	if len(ids) == 0 {
		return nil
	}
	// Live photos: trash/restore the hidden companion video together with its still.
	all := append([]int64{}, ids...)
	rows, err := s.DB.QueryContext(ctx, `SELECT live_video_id FROM media WHERE id IN (`+placeholders(len(ids))+`) AND live_video_id IS NOT NULL`, idArgs(ids)...)
	if err != nil {
		return err
	}
	for rows.Next() {
		var v int64
		rows.Scan(&v)
		all = append(all, v)
	}
	rows.Close()
	var val any
	if trashed {
		val = now()
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE media SET trashed_at=?, updated_at=? WHERE id IN (`+placeholders(len(all))+`)`, append([]any{val, now()}, idArgs(all)...)...)
	return err
}

// FileRef identifies files on disk that may need deleting after a purge.
type FileRef struct {
	SHA string
	Ext string
}

// Purge permanently removes rows and returns file refs no longer referenced by any row.
func (s *Store) Purge(ctx context.Context, ids []int64) ([]FileRef, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var orphan []FileRef
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		all := append([]int64{}, ids...)
		rows, err := tx.QueryContext(ctx, `SELECT live_video_id FROM media WHERE id IN (`+placeholders(len(ids))+`) AND live_video_id IS NOT NULL`, idArgs(ids)...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var v int64
			rows.Scan(&v)
			all = append(all, v)
		}
		rows.Close()
		refs := map[FileRef]bool{}
		rows, err = tx.QueryContext(ctx, `SELECT sha256, ext FROM media WHERE id IN (`+placeholders(len(all))+`)`, idArgs(all)...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var r FileRef
			rows.Scan(&r.SHA, &r.Ext)
			refs[r] = true
		}
		rows.Close()
		for _, id := range all {
			if _, err := tx.ExecContext(ctx, `DELETE FROM media_fts WHERE rowid=?`, id); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM media WHERE id IN (`+placeholders(len(all))+`)`, idArgs(all)...); err != nil {
			return err
		}
		for r := range refs {
			var n int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM media WHERE sha256=?`, r.SHA).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				orphan = append(orphan, r)
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE albums SET cover_id=NULL WHERE cover_id IN (`+placeholders(len(all))+`)`, idArgs(all)...)
		return err
	})
	return orphan, err
}

func (s *Store) TrashedBefore(ctx context.Context, ts int64) ([]int64, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM media WHERE trashed_at IS NOT NULL AND trashed_at < ? AND live_of IS NULL`, ts)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Store) TrashedIDs(ctx context.Context) ([]int64, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM media WHERE trashed_at IS NOT NULL AND live_of IS NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// Duplicate clones rows (sharing the same files on disk). Tags and album memberships are copied.
func (s *Store) Duplicate(ctx context.Context, ids []int64) ([]int64, error) {
	var out []int64
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		for _, id := range ids {
			m, err := scanMedia(tx.QueryRowContext(ctx, `SELECT `+mediaCols+` FROM media m WHERE m.id=? AND m.trashed_at IS NULL AND m.status='ready'`, id))
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			if err != nil {
				return err
			}
			t := now()
			title := m.Title
			if title == "" {
				title = strings.TrimSuffix(m.OrigName, "."+m.Ext)
			}
			res, err := tx.ExecContext(ctx, `INSERT INTO media (sha256,kind,ext,mime,orig_name,size,width,height,duration,fps,vcodec,acodec,container,animated,direct_play,has_web,
				is_live,hidden,title,description,taken_at,sort_ts,created_at,updated_at,lat,lon,camera,rating,favorite,exif_json,status,error,source_id,batch_id,content_id,ocr_text,ai_status,owner_id)
				SELECT sha256,kind,ext,mime,orig_name,size,width,height,duration,fps,vcodec,acodec,container,animated,direct_play,has_web,
				0,0,?,description,taken_at,sort_ts,?,?,lat,lon,camera,rating,favorite,exif_json,status,error,NULL,'','',ocr_text,ai_status,owner_id FROM media WHERE id=?`,
				title+" (copy)", t, t, id)
			if err != nil {
				return err
			}
			nid, _ := res.LastInsertId()
			if _, err := tx.ExecContext(ctx, `INSERT INTO media_tags(media_id,tag_id,source,confidence) SELECT ?,tag_id,source,confidence FROM media_tags WHERE media_id=?`, nid, id); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO album_items(album_id,media_id,position,added_at)
				SELECT album_id, ?, position+1, ? FROM album_items WHERE media_id=?`, nid, t, id); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO media_embeddings(media_id,model,vec) SELECT ?,model,vec FROM media_embeddings WHERE media_id=?`, nid, id); err != nil {
				return err
			}
			if err := s.ReindexFTS(ctx, tx, nid); err != nil {
				return err
			}
			out = append(out, nid)
		}
		return nil
	})
	return out, err
}

// ---- listing --------------------------------------------------------------

type ListParams struct {
	View     string // all|photos|videos|favorites|live|trash|recent
	AlbumID  int64
	TagIDs   []int64
	PersonID int64
	Kind     string
	Q        string
	From, To *int64
	Sort     string
	Dir      string
	Limit    int
	Offset   int
	IDs      []int64 // restrict to these ids (already ordered externally if OrderByIDs)
}

var sortCols = map[string]string{
	"taken": "m.sort_ts", "added": "m.created_at", "name": "m.orig_name COLLATE NOCASE", "size": "m.size", "rating": "m.rating",
}

func ftsQuery(q string) string {
	var parts []string
	for _, f := range strings.FieldsFunc(q, func(r rune) bool {
		return !(r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r > 127)
	}) {
		parts = append(parts, `"`+f+`"*`)
	}
	return strings.Join(parts, " AND ")
}

func (s *Store) ListMedia(ctx context.Context, p ListParams) ([]Item, int, error) {
	var where []string
	var args []any
	join := ""
	if p.View == "trash" {
		where = append(where, "m.trashed_at IS NOT NULL", "m.live_of IS NULL")
	} else {
		where = append(where, "m.trashed_at IS NULL", "m.hidden=0")
	}
	switch p.View {
	case "photos":
		where = append(where, "m.kind='image'")
	case "videos":
		where = append(where, "m.kind='video'")
	case "favorites":
		where = append(where, "m.favorite=1")
	case "live":
		where = append(where, "m.is_live=1")
	}
	if p.Kind == "image" || p.Kind == "video" {
		where = append(where, "m.kind=?")
		args = append(args, p.Kind)
	}
	if p.AlbumID > 0 {
		join = " JOIN album_items ai ON ai.media_id=m.id AND ai.album_id=?"
		args = append([]any{p.AlbumID}, args...)
	}
	for _, t := range p.TagIDs {
		where = append(where, "EXISTS (SELECT 1 FROM media_tags mt WHERE mt.media_id=m.id AND mt.tag_id=?)")
		args = append(args, t)
	}
	if p.PersonID > 0 {
		where = append(where, "EXISTS (SELECT 1 FROM faces f WHERE f.media_id=m.id AND f.person_id=?)")
		args = append(args, p.PersonID)
	}
	if p.From != nil {
		where = append(where, "m.sort_ts>=?")
		args = append(args, *p.From)
	}
	if p.To != nil {
		where = append(where, "m.sort_ts<?")
		args = append(args, *p.To)
	}
	if fq := ftsQuery(p.Q); fq != "" {
		where = append(where, "m.id IN (SELECT rowid FROM media_fts WHERE media_fts MATCH ?)")
		args = append(args, fq)
	}
	if len(p.IDs) > 0 {
		where = append(where, "m.id IN ("+placeholders(len(p.IDs))+")")
		args = append(args, idArgs(p.IDs)...)
	}
	w := " WHERE " + strings.Join(where, " AND ")

	dir := "DESC"
	if strings.EqualFold(p.Dir, "asc") {
		dir = "ASC"
	}
	var order string
	if p.Sort == "manual" && p.AlbumID > 0 {
		order = "ai.position ASC, m.id ASC"
	} else {
		col, ok := sortCols[p.Sort]
		if !ok {
			col = "m.sort_ts"
		}
		if p.View == "recent" {
			col = "m.created_at"
		}
		order = col + " " + dir + ", m.id " + dir
	}
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM media m`+join+w, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if p.Limit <= 0 || p.Limit > 1000 {
		p.Limit = 200
	}
	q := `SELECT ` + mediaCols + ` FROM media m` + join + w + ` ORDER BY ` + order + ` LIMIT ? OFFSET ?`
	rows, err := s.DB.QueryContext(ctx, q, append(args, p.Limit, p.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := make([]Item, 0, p.Limit)
	for rows.Next() {
		m, err := scanMedia(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, m.Item())
	}
	return items, total, rows.Err()
}

// ItemsByIDs returns slim items in the given order (skipping trashed/hidden).
func (s *Store) ItemsByIDs(ctx context.Context, ids []int64) ([]Item, error) {
	ms, err := s.GetMedias(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Item, 0, len(ms))
	for _, m := range ms {
		if m.TrashedAt == nil && !m.Hidden {
			out = append(out, m.Item())
		}
	}
	return out, nil
}

// Live photo pairing -------------------------------------------------------

// FindLiveCandidate looks for an unpaired counterpart for media m.
func (s *Store) FindLiveCandidate(ctx context.Context, m *Media) (*Media, error) {
	wantKind := "video"
	if m.Kind == "video" {
		wantKind = "image"
	}
	var q string
	var args []any
	if m.ContentID != "" {
		q = `SELECT ` + mediaCols + ` FROM media m WHERE m.content_id=? AND m.kind=? AND m.id<>? AND m.status='ready' AND m.is_live=0 AND m.live_of IS NULL AND m.trashed_at IS NULL LIMIT 1`
		args = []any{m.ContentID, wantKind, m.ID}
		c, err := scanMedia(s.DB.QueryRowContext(ctx, q, args...))
		if err == nil {
			return c, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	}
	if m.BatchID == "" {
		return nil, ErrNotFound
	}
	stem := strings.ToLower(strings.TrimSuffix(m.OrigName, "."+m.Ext))
	if i := strings.LastIndex(m.OrigName, "."); i > 0 {
		stem = strings.ToLower(m.OrigName[:i])
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+mediaCols+` FROM media m WHERE m.batch_id=? AND m.kind=? AND m.id<>? AND m.status='ready' AND m.is_live=0 AND m.live_of IS NULL AND m.trashed_at IS NULL`, m.BatchID, wantKind, m.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		c, err := scanMedia(rows)
		if err != nil {
			return nil, err
		}
		cs := strings.ToLower(c.OrigName)
		if i := strings.LastIndex(cs, "."); i > 0 {
			cs = cs[:i]
		}
		if cs == stem {
			return c, nil
		}
	}
	return nil, ErrNotFound
}

func (s *Store) PairLive(ctx context.Context, imageID, videoID int64) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE media SET is_live=1, live_video_id=?, updated_at=? WHERE id=?`, videoID, now(), imageID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE media SET hidden=1, live_of=?, updated_at=? WHERE id=?`, imageID, now(), videoID)
		return err
	})
}

type Stats struct {
	Photos, Videos, Trashed, Albums, Tags, People int
	Bytes                                         int64
	JobsQueued, JobsRunning, JobsFailed           int
}

func (s *Store) Stats(ctx context.Context) (Stats, error) {
	var st Stats
	err := s.DB.QueryRowContext(ctx, `SELECT
	 COALESCE(SUM(kind='image' AND hidden=0 AND trashed_at IS NULL),0),
	 COALESCE(SUM(kind='video' AND hidden=0 AND trashed_at IS NULL),0),
	 COALESCE(SUM(trashed_at IS NOT NULL AND live_of IS NULL),0),
	 COALESCE(SUM(size),0) FROM media`).Scan(&st.Photos, &st.Videos, &st.Trashed, &st.Bytes)
	if err != nil {
		return st, err
	}
	s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM albums`).Scan(&st.Albums)
	s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM tags`).Scan(&st.Tags)
	s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM people WHERE hidden=0`).Scan(&st.People)
	s.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(status='queued'),0), COALESCE(SUM(status='running'),0), COALESCE(SUM(status='failed'),0) FROM jobs`).Scan(&st.JobsQueued, &st.JobsRunning, &st.JobsFailed)
	return st, nil
}

// CopyTagsAlbums copies tags and album memberships (placed right after the original) from one item to another.
func (s *Store) CopyTagsAlbums(ctx context.Context, from, to int64) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO media_tags(media_id,tag_id,source,confidence) SELECT ?,tag_id,source,confidence FROM media_tags WHERE media_id=?`, to, from); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO album_items(album_id,media_id,position,added_at) SELECT album_id,?,position,? FROM album_items WHERE media_id=?`, to, now(), from); err != nil {
			return err
		}
		return s.ReindexFTS(ctx, tx, to)
	})
}

// FTSIDs returns ids matching a full-text query, best first.
func (s *Store) FTSIDs(ctx context.Context, q string, limit int) ([]int64, error) {
	fq := ftsQuery(q)
	if fq == "" {
		return nil, nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT rowid FROM media_fts WHERE media_fts MATCH ? ORDER BY rank LIMIT ?`, fq, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
