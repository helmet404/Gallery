package store

import (
	"context"
	"database/sql"
	"errors"
)

type User struct {
	ID        int64  `json:"id"`
	Username  string `json:"username"`
	IsAdmin   bool   `json:"is_admin"`
	CreatedAt int64  `json:"created_at"`
	PassHash  string `json:"-"`
}

func (s *Store) UserCount(ctx context.Context) (int, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

func (s *Store) CreateUser(ctx context.Context, name, hash string, admin bool) (int64, error) {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO users(username,pass_hash,is_admin,created_at) VALUES (?,?,?,?)`, name, hash, b2i(admin), now())
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) UserByName(ctx context.Context, name string) (*User, error) {
	var u User
	var adm int
	err := s.DB.QueryRowContext(ctx, `SELECT id,username,pass_hash,is_admin,created_at FROM users WHERE username=?`, name).Scan(&u.ID, &u.Username, &u.PassHash, &adm, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	u.IsAdmin = adm == 1
	return &u, err
}

func (s *Store) UserByID(ctx context.Context, id int64) (*User, error) {
	var u User
	var adm int
	err := s.DB.QueryRowContext(ctx, `SELECT id,username,pass_hash,is_admin,created_at FROM users WHERE id=?`, id).Scan(&u.ID, &u.Username, &u.PassHash, &adm, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	u.IsAdmin = adm == 1
	return &u, err
}

func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id,username,is_admin,created_at FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		var u User
		var adm int
		rows.Scan(&u.ID, &u.Username, &adm, &u.CreatedAt)
		u.IsAdmin = adm == 1
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) DeleteUser(ctx context.Context, id int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM users WHERE id=?`, id)
	return err
}

func (s *Store) SetPassword(ctx context.Context, id int64, hash string) error {
	if _, err := s.DB.ExecContext(ctx, `UPDATE users SET pass_hash=? WHERE id=?`, hash, id); err != nil {
		return err
	}
	return nil
}

func (s *Store) CreateSession(ctx context.Context, tokenHash string, uid int64, ttlSecs int64) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO sessions(token_hash,user_id,expires_at,created_at) VALUES (?,?,?,?)`, tokenHash, uid, now()+ttlSecs, now())
	return err
}

func (s *Store) SessionUser(ctx context.Context, tokenHash string) (*User, error) {
	var u User
	var adm int
	err := s.DB.QueryRowContext(ctx, `SELECT u.id,u.username,u.is_admin,u.created_at FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.token_hash=? AND s.expires_at>?`, tokenHash, now()).
		Scan(&u.ID, &u.Username, &adm, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	u.IsAdmin = adm == 1
	return &u, err
}

func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash=?`, tokenHash)
	return err
}

func (s *Store) DeleteUserSessions(ctx context.Context, uid int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE user_id=?`, uid)
	return err
}

func (s *Store) CleanSessions(ctx context.Context) {
	s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at<?`, now())
}
