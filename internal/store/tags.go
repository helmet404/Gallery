package store

import (
	"context"
	"database/sql"
	"strings"
)

type Tag struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
	AI    int    `json:"ai_count"`
}

type MediaTag struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	Source     string  `json:"source"`
	Confidence float64 `json:"confidence"`
}

func NormTag(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 64 {
		s = s[:64]
	}
	return s
}

func (s *Store) ListTags(ctx context.Context) ([]Tag, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT t.id,t.name,
		COUNT(m.id), COALESCE(SUM(mt.source='ai'),0)
		FROM tags t LEFT JOIN media_tags mt ON mt.tag_id=t.id
		LEFT JOIN media m ON m.id=mt.media_id AND m.trashed_at IS NULL AND m.hidden=0
		GROUP BY t.id ORDER BY t.name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Tag{}
	for rows.Next() {
		var t Tag
		rows.Scan(&t.ID, &t.Name, &t.Count, &t.AI)
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) tagID(ctx context.Context, tx execer, name string) (int64, error) {
	var id int64
	err := tx.QueryRowContext(ctx, `SELECT id FROM tags WHERE name=?`, name).Scan(&id)
	if err == nil {
		return id, nil
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO tags(name) VALUES (?)`, name)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// ApplyTags adds/removes user tags for the given media. Adding upgrades AI tags to user tags.
func (s *Store) ApplyTags(ctx context.Context, ids []int64, add, remove []string) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		var addIDs, remIDs []int64
		for _, n := range add {
			if n = NormTag(n); n != "" {
				id, err := s.tagID(ctx, tx, n)
				if err != nil {
					return err
				}
				addIDs = append(addIDs, id)
			}
		}
		for _, n := range remove {
			if n = NormTag(n); n != "" {
				var id int64
				if err := tx.QueryRowContext(ctx, `SELECT id FROM tags WHERE name=?`, n).Scan(&id); err == nil {
					remIDs = append(remIDs, id)
				}
			}
		}
		for _, mid := range ids {
			for _, tid := range addIDs {
				if _, err := tx.ExecContext(ctx, `INSERT INTO media_tags(media_id,tag_id,source,confidence) VALUES (?,?, 'user', 1)
					ON CONFLICT(media_id,tag_id) DO UPDATE SET source='user', confidence=1`, mid, tid); err != nil {
					return err
				}
			}
			for _, tid := range remIDs {
				if _, err := tx.ExecContext(ctx, `DELETE FROM media_tags WHERE media_id=? AND tag_id=?`, mid, tid); err != nil {
					return err
				}
			}
			if err := s.ReindexFTS(ctx, tx, mid); err != nil {
				return err
			}
		}
		return nil
	})
}

// SetAITags replaces AI-sourced tags for a media item; never overrides user tags.
func (s *Store) SetAITags(ctx context.Context, id int64, tags map[string]float64) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM media_tags WHERE media_id=? AND source='ai'`, id); err != nil {
			return err
		}
		for name, conf := range tags {
			name = NormTag(name)
			if name == "" {
				continue
			}
			tid, err := s.tagID(ctx, tx, name)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO media_tags(media_id,tag_id,source,confidence) VALUES (?,?, 'ai', ?)`, id, tid, conf); err != nil {
				return err
			}
		}
		return s.ReindexFTS(ctx, tx, id)
	})
}

func (s *Store) TagsOfMedia(ctx context.Context, id int64) ([]MediaTag, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT t.id,t.name,mt.source,mt.confidence FROM media_tags mt JOIN tags t ON t.id=mt.tag_id WHERE mt.media_id=? ORDER BY mt.source, t.name`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MediaTag{}
	for rows.Next() {
		var t MediaTag
		rows.Scan(&t.ID, &t.Name, &t.Source, &t.Confidence)
		out = append(out, t)
	}
	return out, rows.Err()
}

// RenameTag renames a tag, merging into an existing one of the same name.
func (s *Store) RenameTag(ctx context.Context, id int64, name string) error {
	name = NormTag(name)
	if name == "" {
		return nil
	}
	return s.Tx(ctx, func(tx *sql.Tx) error {
		var other int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM tags WHERE name=? AND id<>?`, name, id).Scan(&other)
		if err == nil {
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO media_tags(media_id,tag_id,source,confidence) SELECT media_id,?,source,confidence FROM media_tags WHERE tag_id=?`, other, id); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM tags WHERE id=?`, id); err != nil {
				return err
			}
		} else if _, err := tx.ExecContext(ctx, `UPDATE tags SET name=? WHERE id=?`, name, id); err != nil {
			return err
		}
		return rebuildFTS(ctx, tx)
	})
}

func rebuildFTS(ctx context.Context, tx execer) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM media_fts`); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO media_fts(rowid,title,description,name,tags,ocr)
		SELECT m.id,m.title,m.description,m.orig_name,COALESCE((SELECT group_concat(t.name,' ') FROM media_tags mt JOIN tags t ON t.id=mt.tag_id WHERE mt.media_id=m.id),''),m.ocr_text FROM media m`)
	return err
}

func (s *Store) DeleteTag(ctx context.Context, id int64) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM tags WHERE id=?`, id); err != nil {
			return err
		}
		return rebuildFTS(ctx, tx)
	})
}
