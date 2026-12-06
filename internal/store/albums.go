package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

type Album struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	ParentID    *int64 `json:"parent_id"`
	CoverID     *int64 `json:"cover_id"`
	Sort        string `json:"sort"`
	SortDir     string `json:"sort_dir"`
	Count       int    `json:"count"`
	CreatedAt   int64  `json:"created_at"`
}

func (s *Store) ListAlbums(ctx context.Context) ([]Album, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT a.id,a.name,a.description,a.parent_id,
		COALESCE(a.cover_id, (SELECT ai.media_id FROM album_items ai JOIN media m ON m.id=ai.media_id WHERE ai.album_id=a.id AND m.trashed_at IS NULL AND m.hidden=0 ORDER BY ai.position, ai.media_id LIMIT 1)),
		a.sort,a.sort_dir,
		(SELECT COUNT(*) FROM album_items ai JOIN media m ON m.id=ai.media_id WHERE ai.album_id=a.id AND m.trashed_at IS NULL AND m.hidden=0),
		a.created_at FROM albums a ORDER BY a.name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Album{}
	for rows.Next() {
		var a Album
		if err := rows.Scan(&a.ID, &a.Name, &a.Description, &a.ParentID, &a.CoverID, &a.Sort, &a.SortDir, &a.Count, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) GetAlbum(ctx context.Context, id int64) (*Album, error) {
	albums, err := s.ListAlbums(ctx)
	if err != nil {
		return nil, err
	}
	for i := range albums {
		if albums[i].ID == id {
			return &albums[i], nil
		}
	}
	return nil, ErrNotFound
}

func (s *Store) CreateAlbum(ctx context.Context, name, desc string, parent *int64) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO albums(name,description,parent_id,created_at) VALUES (?,?,?,?)`, strings.TrimSpace(name), desc, parent, now())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

type AlbumPatch struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	ParentID    *int64  `json:"parent_id"`
	ClearParent bool    `json:"clear_parent"`
	CoverID     *int64  `json:"cover_id"`
	Sort        *string `json:"sort"`
	SortDir     *string `json:"sort_dir"`
}

func (s *Store) PatchAlbum(ctx context.Context, id int64, p AlbumPatch) error {
	var sets []string
	var args []any
	add := func(c string, v any) { sets = append(sets, c+"=?"); args = append(args, v) }
	if p.Name != nil && strings.TrimSpace(*p.Name) != "" {
		add("name", strings.TrimSpace(*p.Name))
	}
	if p.Description != nil {
		add("description", *p.Description)
	}
	if p.ClearParent {
		sets = append(sets, "parent_id=NULL")
	} else if p.ParentID != nil {
		if *p.ParentID == id {
			return errors.New("album cannot be its own parent")
		}
		// prevent cycles
		cur := *p.ParentID
		for i := 0; i < 64 && cur != 0; i++ {
			if cur == id {
				return errors.New("album cannot be moved inside its own descendant")
			}
			var par sql.NullInt64
			if err := s.DB.QueryRowContext(ctx, `SELECT parent_id FROM albums WHERE id=?`, cur).Scan(&par); err != nil {
				break
			}
			cur = par.Int64
		}
		add("parent_id", *p.ParentID)
	}
	if p.CoverID != nil {
		if *p.CoverID == 0 {
			sets = append(sets, "cover_id=NULL")
		} else {
			add("cover_id", *p.CoverID)
		}
	}
	if p.Sort != nil {
		switch *p.Sort {
		case "manual", "taken", "added", "name", "size", "rating":
			add("sort", *p.Sort)
		}
	}
	if p.SortDir != nil && (*p.SortDir == "asc" || *p.SortDir == "desc") {
		add("sort_dir", *p.SortDir)
	}
	if len(sets) == 0 {
		return nil
	}
	args = append(args, id)
	_, err := s.DB.ExecContext(ctx, `UPDATE albums SET `+strings.Join(sets, ",")+` WHERE id=?`, args...)
	return err
}

func (s *Store) DeleteAlbum(ctx context.Context, id int64) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		var par sql.NullInt64
		tx.QueryRowContext(ctx, `SELECT parent_id FROM albums WHERE id=?`, id).Scan(&par)
		if _, err := tx.ExecContext(ctx, `UPDATE albums SET parent_id=? WHERE parent_id=?`, par, id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM albums WHERE id=?`, id)
		return err
	})
}

func (s *Store) AddToAlbum(ctx context.Context, albumID int64, ids []int64) (int, error) {
	n := 0
	err := s.Tx(ctx, func(tx *sql.Tx) error {
		var pos int64
		tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(position),0) FROM album_items WHERE album_id=?`, albumID).Scan(&pos)
		for _, id := range ids {
			pos++
			res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO album_items(album_id,media_id,position,added_at)
				SELECT ?, id, ?, ? FROM media WHERE id=?`, albumID, pos, now(), id)
			if err != nil {
				return err
			}
			if c, _ := res.RowsAffected(); c > 0 {
				n++
				// bring the live companion along invisibly? no: companions stay hidden.
			}
		}
		return nil
	})
	return n, err
}

func (s *Store) RemoveFromAlbum(ctx context.Context, albumID int64, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := s.DB.ExecContext(ctx, `DELETE FROM album_items WHERE album_id=? AND media_id IN (`+placeholders(len(ids))+`)`, append([]any{albumID}, idArgs(ids)...)...)
	return err
}

func (s *Store) MoveBetweenAlbums(ctx context.Context, from, to int64, ids []int64) error {
	if _, err := s.AddToAlbum(ctx, to, ids); err != nil {
		return err
	}
	if from > 0 && from != to {
		return s.RemoveFromAlbum(ctx, from, ids)
	}
	return nil
}

// SetAlbumOrder stores the manual order. ids listed first, remaining items keep relative order after them.
func (s *Store) SetAlbumOrder(ctx context.Context, albumID int64, ids []int64) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		for i, id := range ids {
			if _, err := tx.ExecContext(ctx, `UPDATE album_items SET position=? WHERE album_id=? AND media_id=?`, i+1, albumID, id); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `UPDATE albums SET sort='manual', sort_dir='asc' WHERE id=?`, albumID)
		return err
	})
}

func (s *Store) AlbumsOfMedia(ctx context.Context, id int64) ([]Album, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT a.id,a.name FROM albums a JOIN album_items ai ON ai.album_id=a.id WHERE ai.media_id=? ORDER BY a.name COLLATE NOCASE`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Album{}
	for rows.Next() {
		var a Album
		rows.Scan(&a.ID, &a.Name)
		out = append(out, a)
	}
	return out, rows.Err()
}
