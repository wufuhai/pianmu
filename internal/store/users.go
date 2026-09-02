package store

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

const (
	UserRoleAdmin = "admin"
	UserRoleUser  = "user"

	UserStatusActive  = "active"
	UserStatusPending = "pending"
	UserStatusDisabled = "disabled"
)

type User struct {
	ID           int64
	Username     string
	PasswordHash string
	Role         string
	Status       string
	CreatedAt    string
	ApprovedAt   string
}

func (s *Store) migrateUsers() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS users (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  username TEXT NOT NULL UNIQUE COLLATE NOCASE,
  password_hash TEXT NOT NULL DEFAULT '',
  role TEXT NOT NULL,
  status TEXT NOT NULL,
  created_at TEXT NOT NULL,
  approved_at TEXT
);
CREATE TABLE IF NOT EXISTS sessions (
  token TEXT PRIMARY KEY,
  user_id INTEGER NOT NULL,
  expires_at TEXT NOT NULL,
  FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_sessions_expires ON sessions(expires_at);
`)
	if err != nil {
		return err
	}
	return s.ensureAdminUser()
}

func (s *Store) ensureAdminUser() error {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM users WHERE role = ?`, UserRoleAdmin).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	_, err := s.db.Exec(`INSERT INTO users(username, password_hash, role, status, created_at)
VALUES(?, '', ?, ?, ?)`, "admin", UserRoleAdmin, UserStatusActive, time.Now().UTC().Format(time.RFC3339))
	return err
}

func normalizeUsername(name string) (string, error) {
	name = strings.TrimSpace(name)
	if len(name) < 3 || len(name) > 32 {
		return "", fmt.Errorf("用户名须 3–32 个字符")
	}
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			continue
		}
		return "", fmt.Errorf("用户名仅允许字母、数字、_、-")
	}
	return name, nil
}

func (s *Store) UserByUsername(name string) (*User, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil
	}
	var u User
	err := s.db.QueryRow(`
SELECT id, username, password_hash, role, status, created_at, COALESCE(approved_at, '')
FROM users WHERE username = ? COLLATE NOCASE`, name).Scan(
		&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.Status, &u.CreatedAt, &u.ApprovedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Store) UserByID(id int64) (*User, error) {
	var u User
	err := s.db.QueryRow(`
SELECT id, username, password_hash, role, status, created_at, COALESCE(approved_at, '')
FROM users WHERE id = ?`, id).Scan(
		&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.Status, &u.CreatedAt, &u.ApprovedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (s *Store) CreateUser(username, passwordHash, role, status string) error {
	username, err := normalizeUsername(username)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO users(username, password_hash, role, status, created_at)
VALUES(?, ?, ?, ?, ?)`, username, passwordHash, role, status, time.Now().UTC().Format(time.RFC3339))
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return fmt.Errorf("用户名已存在")
	}
	return err
}

func (s *Store) SetUserPassword(id int64, hash string) error {
	_, err := s.db.Exec(`UPDATE users SET password_hash = ? WHERE id = ?`, hash, id)
	return err
}

func (s *Store) ApproveUser(id int64) error {
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.Exec(`UPDATE users SET status = ?, approved_at = ? WHERE id = ? AND role = ? AND status = ?`,
		UserStatusActive, now, id, UserRoleUser, UserStatusPending)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("用户不存在或不在待审批状态")
	}
	return nil
}

func (s *Store) DisableUser(id int64) error {
	res, err := s.db.Exec(`UPDATE users SET status = ? WHERE id = ? AND role = ?`, UserStatusDisabled, id, UserRoleUser)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("只能停用普通注册用户")
	}
	_, _ = s.db.Exec(`DELETE FROM sessions WHERE user_id = ?`, id)
	return nil
}

func (s *Store) ListPendingUsers() ([]User, error) {
	return s.listUsers(`WHERE role = ? AND status = ? ORDER BY created_at`, UserRoleUser, UserStatusPending)
}

func (s *Store) ListActiveUsers() ([]User, error) {
	return s.listUsers(`WHERE role = ? AND status = ? ORDER BY username`, UserRoleUser, UserStatusActive)
}

func (s *Store) listUsers(where string, args ...any) ([]User, error) {
	rows, err := s.db.Query(`SELECT id, username, password_hash, role, status, created_at, COALESCE(approved_at, '')
FROM users `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.Status, &u.CreatedAt, &u.ApprovedAt); err != nil {
			return nil, err
		}
		u.PasswordHash = ""
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) CreateSession(userID int64, token string, expires time.Time) error {
	_, err := s.db.Exec(`INSERT INTO sessions(token, user_id, expires_at) VALUES(?, ?, ?)`,
		token, userID, expires.UTC().Format(time.RFC3339))
	return err
}

func (s *Store) DeleteSession(token string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE token = ?`, token)
	return err
}

func (s *Store) UserBySession(token string) (*User, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, nil
	}
	now := time.Now().UTC().Format(time.RFC3339)
	var userID int64
	err := s.db.QueryRow(`SELECT user_id FROM sessions WHERE token = ? AND expires_at > ?`, token, now).Scan(&userID)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.UserByID(userID)
}

func (s *Store) PurgeExpiredSessions() {
	now := time.Now().UTC().Format(time.RFC3339)
	_, _ = s.db.Exec(`DELETE FROM sessions WHERE expires_at <= ?`, now)
}
