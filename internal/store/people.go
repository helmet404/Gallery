package store

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"math"
)

func F32ToBytes(v []float32) []byte {
	b := make([]byte, len(v)*4)
	for i, f := range v {
		binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(f))
	}
	return b
}

func BytesToF32(b []byte) []float32 {
	n := len(b) / 4
	v := make([]float32, n)
	for i := 0; i < n; i++ {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return v
}

// ---- embeddings -----------------------------------------------------------

func (s *Store) SaveEmbedding(ctx context.Context, id int64, model string, vec []float32) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO media_embeddings(media_id,model,vec) VALUES (?,?,?)
		ON CONFLICT(media_id) DO UPDATE SET model=excluded.model, vec=excluded.vec`, id, model, F32ToBytes(vec))
	return err
}

type EmbRow struct {
	ID  int64
	Vec []float32
}

func (s *Store) AllEmbeddings(ctx context.Context) ([]EmbRow, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT media_id, vec FROM media_embeddings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EmbRow
	for rows.Next() {
		var r EmbRow
		var b []byte
		if err := rows.Scan(&r.ID, &b); err != nil {
			return nil, err
		}
		r.Vec = BytesToF32(b)
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) GetEmbedding(ctx context.Context, id int64) ([]float32, error) {
	var b []byte
	err := s.DB.QueryRowContext(ctx, `SELECT vec FROM media_embeddings WHERE media_id=?`, id).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return BytesToF32(b), err
}

// ---- people / faces -------------------------------------------------------

type Person struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Count       int    `json:"count"`
	CoverFaceID *int64 `json:"cover_face_id"`
}

type Face struct {
	ID       int64   `json:"id"`
	MediaID  int64   `json:"media_id"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	W        float64 `json:"w"`
	H        float64 `json:"h"`
	Score    float64 `json:"score"`
	PersonID *int64  `json:"person_id"`
	Name     string  `json:"name,omitempty"`
}

type NewFace struct {
	X, Y, W, H, Score float64
	Embedding         []float32
}

type personCentroid struct {
	id  int64
	sum []float32
	n   int
}

func norm(v []float32) []float32 {
	var s float64
	for _, x := range v {
		s += float64(x) * float64(x)
	}
	if s == 0 {
		return v
	}
	inv := float32(1 / math.Sqrt(s))
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = x * inv
	}
	return out
}

func dot(a, b []float32) float64 {
	if len(a) != len(b) {
		return -1
	}
	var s float64
	for i := range a {
		s += float64(a[i]) * float64(b[i])
	}
	return s
}

// ReplaceFaces stores detected faces for a media item and assigns each to the
// nearest existing person (cosine >= threshold) or creates a new unnamed person.
func (s *Store) ReplaceFaces(ctx context.Context, mediaID int64, faces []NewFace, threshold float64) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		// detach old faces (and fix their person counters)
		rows, err := tx.QueryContext(ctx, `SELECT person_id, embedding FROM faces WHERE media_id=? AND person_id IS NOT NULL`, mediaID)
		if err != nil {
			return err
		}
		type old struct {
			pid int64
			emb []float32
		}
		var olds []old
		for rows.Next() {
			var o old
			var b []byte
			rows.Scan(&o.pid, &b)
			o.emb = BytesToF32(b)
			olds = append(olds, o)
		}
		rows.Close()
		for _, o := range olds {
			if err := adjustPerson(ctx, tx, o.pid, o.emb, -1); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM faces WHERE media_id=?`, mediaID); err != nil {
			return err
		}
		// load centroids
		prow, err := tx.QueryContext(ctx, `SELECT id, centroid, n FROM people WHERE n>0 AND centroid IS NOT NULL`)
		if err != nil {
			return err
		}
		var cents []personCentroid
		for prow.Next() {
			var c personCentroid
			var b []byte
			prow.Scan(&c.id, &b, &c.n)
			c.sum = BytesToF32(b)
			cents = append(cents, c)
		}
		prow.Close()
		for _, f := range faces {
			if len(f.Embedding) == 0 {
				continue
			}
			e := norm(f.Embedding)
			best, bestSim := int64(0), -1.0
			for _, c := range cents {
				if sim := dot(e, norm(c.sum)); sim > bestSim {
					best, bestSim = c.id, sim
				}
			}
			var pid int64
			if best != 0 && bestSim >= threshold {
				pid = best
			} else {
				res, err := tx.ExecContext(ctx, `INSERT INTO people(name,n) VALUES ('',0)`)
				if err != nil {
					return err
				}
				pid, _ = res.LastInsertId()
				cents = append(cents, personCentroid{id: pid, sum: make([]float32, len(e))})
			}
			res, err := tx.ExecContext(ctx, `INSERT INTO faces(media_id,x,y,w,h,score,embedding,person_id) VALUES (?,?,?,?,?,?,?,?)`,
				mediaID, f.X, f.Y, f.W, f.H, f.Score, F32ToBytes(e), pid)
			if err != nil {
				return err
			}
			fid, _ := res.LastInsertId()
			if err := adjustPerson(ctx, tx, pid, e, +1); err != nil {
				return err
			}
			tx.ExecContext(ctx, `UPDATE people SET cover_face_id=COALESCE(cover_face_id, ?) WHERE id=?`, fid, pid)
			for i := range cents {
				if cents[i].id == pid {
					for j := range cents[i].sum {
						cents[i].sum[j] += e[j]
					}
					cents[i].n++
				}
			}
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM people WHERE n<=0 AND name=''`)
		return err
	})
}

func adjustPerson(ctx context.Context, tx *sql.Tx, pid int64, emb []float32, sign int) error {
	var b []byte
	var n int
	err := tx.QueryRowContext(ctx, `SELECT centroid, n FROM people WHERE id=?`, pid).Scan(&b, &n)
	if err != nil {
		return nil
	}
	sum := BytesToF32(b)
	if len(sum) != len(emb) {
		sum = make([]float32, len(emb))
	}
	for i := range sum {
		sum[i] += float32(sign) * emb[i]
	}
	n += sign
	if n < 0 {
		n = 0
	}
	_, err = tx.ExecContext(ctx, `UPDATE people SET centroid=?, n=? WHERE id=?`, F32ToBytes(sum), n, pid)
	return err
}

func (s *Store) ListPeople(ctx context.Context, includeHidden bool) ([]Person, error) {
	q := `SELECT p.id,p.name,
		(SELECT COUNT(DISTINCT f.media_id) FROM faces f JOIN media m ON m.id=f.media_id WHERE f.person_id=p.id AND m.trashed_at IS NULL),
		p.cover_face_id FROM people p WHERE p.n>0`
	if !includeHidden {
		q += ` AND p.hidden=0`
	}
	q += ` ORDER BY (p.name='') , p.name COLLATE NOCASE, 3 DESC`
	rows, err := s.DB.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Person{}
	for rows.Next() {
		var p Person
		rows.Scan(&p.ID, &p.Name, &p.Count, &p.CoverFaceID)
		if p.Count > 0 {
			out = append(out, p)
		}
	}
	return out, rows.Err()
}

func (s *Store) RenamePerson(ctx context.Context, id int64, name string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE people SET name=? WHERE id=?`, name, id)
	return err
}

func (s *Store) HidePerson(ctx context.Context, id int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE people SET hidden=1 WHERE id=?`, id)
	return err
}

func (s *Store) MergePeople(ctx context.Context, from, into int64) error {
	if from == into {
		return nil
	}
	return s.Tx(ctx, func(tx *sql.Tx) error {
		var b1, b2 []byte
		var n1, n2 int
		if err := tx.QueryRowContext(ctx, `SELECT centroid,n FROM people WHERE id=?`, from).Scan(&b1, &n1); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `SELECT centroid,n FROM people WHERE id=?`, into).Scan(&b2, &n2); err != nil {
			return err
		}
		a, b := BytesToF32(b1), BytesToF32(b2)
		if len(a) == len(b) {
			for i := range b {
				b[i] += a[i]
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE faces SET person_id=? WHERE person_id=?`, into, from); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE people SET centroid=?, n=? WHERE id=?`, F32ToBytes(b), n1+n2, into); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM people WHERE id=?`, from)
		return err
	})
}

func (s *Store) FacesOfMedia(ctx context.Context, id int64) ([]Face, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT f.id,f.media_id,f.x,f.y,f.w,f.h,f.score,f.person_id,COALESCE(p.name,'') FROM faces f LEFT JOIN people p ON p.id=f.person_id WHERE f.media_id=? ORDER BY f.x`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Face{}
	for rows.Next() {
		var f Face
		rows.Scan(&f.ID, &f.MediaID, &f.X, &f.Y, &f.W, &f.H, &f.Score, &f.PersonID, &f.Name)
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Store) GetFace(ctx context.Context, id int64) (*Face, error) {
	var f Face
	err := s.DB.QueryRowContext(ctx, `SELECT id,media_id,x,y,w,h,score,person_id FROM faces WHERE id=?`, id).Scan(&f.ID, &f.MediaID, &f.X, &f.Y, &f.W, &f.H, &f.Score, &f.PersonID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &f, err
}

func (s *Store) ClearFaces(ctx context.Context) error {
	return s.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM faces`); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM people WHERE name=''`)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE people SET n=0, centroid=NULL`)
		return err
	})
}
