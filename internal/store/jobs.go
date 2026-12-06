package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

type Job struct {
	ID       int64
	Type     string
	MediaID  int64
	Payload  string
	Attempts int
}

func (s *Store) EnqueueJob(ctx context.Context, typ string, mediaID int64, payload string, priority int) (int64, error) {
	if payload == "" {
		payload = "{}"
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO jobs(type,media_id,payload,priority,created_at) VALUES (?,?,?,?,?)`, typ, nullID(mediaID), payload, priority, now())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func nullID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

// ClaimJob atomically takes the next runnable job of the given types.
func (s *Store) ClaimJob(ctx context.Context, types []string) (*Job, error) {
	args := []any{now(), now()}
	for _, t := range types {
		args = append(args, t)
	}
	var j Job
	var mid sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `UPDATE jobs SET status='running', started_at=?, attempts=attempts+1
		WHERE id=(SELECT id FROM jobs WHERE status='queued' AND run_after<=? AND type IN (`+placeholders(len(types))+`) ORDER BY priority DESC, id LIMIT 1)
		RETURNING id,type,media_id,payload,attempts`, args...).Scan(&j.ID, &j.Type, &mid, &j.Payload, &j.Attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	j.MediaID = mid.Int64
	return &j, nil
}

func (s *Store) FinishJob(ctx context.Context, id int64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE jobs SET status='done', progress=1, finished_at=?, error='' WHERE id=?`, now(), id)
	return err
}

// FailJob marks a job failed or re-queues it with backoff.
func (s *Store) FailJob(ctx context.Context, id int64, errMsg string, attempts, maxAttempts int) (retry bool, err error) {
	if len(errMsg) > 2000 {
		errMsg = errMsg[:2000]
	}
	if attempts < maxAttempts {
		backoff := int64(10 << uint(attempts)) // 20s, 40s, 80s ...
		_, err = s.DB.ExecContext(ctx, `UPDATE jobs SET status='queued', error=?, run_after=? WHERE id=?`, errMsg, now()+backoff, id)
		return true, err
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE jobs SET status='failed', error=?, finished_at=? WHERE id=?`, errMsg, now(), id)
	return false, err
}

func (s *Store) ResetRunningJobs(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE jobs SET status='queued' WHERE status='running'`)
	return err
}

func (s *Store) CleanOldJobs(ctx context.Context) {
	s.DB.ExecContext(ctx, `DELETE FROM jobs WHERE status IN ('done','failed') AND finished_at < ?`, now()-7*86400)
}

func (s *Store) HasPendingJob(ctx context.Context, typ string, mediaID int64) bool {
	var n int
	s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs WHERE type=? AND media_id=? AND status IN ('queued','running')`, typ, mediaID).Scan(&n)
	return n > 0
}

type JobRow struct {
	ID       int64   `json:"id"`
	Type     string  `json:"type"`
	MediaID  int64   `json:"media_id"`
	Status   string  `json:"status"`
	Progress float64 `json:"progress"`
	Error    string  `json:"error,omitempty"`
}

func (s *Store) RecentJobs(ctx context.Context, limit int) ([]JobRow, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,type,COALESCE(media_id,0),status,progress,error FROM jobs
		WHERE status IN ('queued','running','failed') ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []JobRow{}
	for rows.Next() {
		var j JobRow
		rows.Scan(&j.ID, &j.Type, &j.MediaID, &j.Status, &j.Progress, &j.Error)
		out = append(out, j)
	}
	return out, rows.Err()
}

func (s *Store) RetryFailedJobs(ctx context.Context) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `UPDATE jobs SET status='queued', attempts=0, run_after=0 WHERE status='failed'`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// MediaIDsNeedingAI returns ready, non-trashed media without finished AI analysis.
func (s *Store) MediaIDsForAI(ctx context.Context, all bool) ([]int64, error) {
	q := `SELECT id FROM media WHERE status='ready' AND hidden=0 AND trashed_at IS NULL`
	if !all {
		q += ` AND ai_status IN ('none','failed')`
	}
	rows, err := s.DB.QueryContext(ctx, q)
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

func (s *Store) AllMediaIDs(ctx context.Context, where string) ([]int64, error) {
	if strings.TrimSpace(where) == "" {
		where = "1=1"
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM media WHERE `+where)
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
