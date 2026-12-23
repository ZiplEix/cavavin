package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"caveavin/backend/internal/model"

	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

var (
	ErrNotFound           = errors.New("not found")
	ErrInvalidInput       = errors.New("invalid input")
	ErrUnauthorized       = errors.New("invalid credentials")
	ErrUsernameTaken      = errors.New("username already exists")
	ErrCannotDeleteAdmin  = errors.New("cannot delete the last admin account")
)

type SQLiteStore struct {
	db *sql.DB
}

func Open(path string) (*SQLiteStore, error) {
	if path != ":memory:" && !strings.HasPrefix(path, "file:") {
		if dir := filepath.Dir(path); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("create db directory: %w", err)
			}
		}
	}

	dsn := path
	if !strings.Contains(dsn, "?") {
		dsn += "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)"
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)

	s := &SQLiteStore{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate sqlite: %w", err)
	}
	return s, nil
}

func (s *SQLiteStore) Close() error {
	return s.db.Close()
}

func (s *SQLiteStore) migrate() error {
	const schema = `
CREATE TABLE IF NOT EXISTS users (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	username TEXT NOT NULL UNIQUE,
	display_name TEXT NOT NULL,
	password_hash TEXT NOT NULL,
	role TEXT NOT NULL DEFAULT 'user',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS auth_sessions (
	token TEXT PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	created_at TEXT NOT NULL,
	expires_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_auth_sessions_user_id ON auth_sessions(user_id);

CREATE TABLE IF NOT EXISTS account_requests (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	desired_username TEXT NOT NULL DEFAULT '',
	message TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'pending',
	webhook_sent INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS bottles (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id INTEGER NOT NULL DEFAULT 1,
	barcode TEXT NOT NULL DEFAULT '',
	name TEXT NOT NULL,
	display_name TEXT NOT NULL DEFAULT '',
	producer TEXT NOT NULL DEFAULT '',
	color TEXT NOT NULL DEFAULT 'red',
	region TEXT NOT NULL DEFAULT '',
	vintage INTEGER,
	quantity INTEGER NOT NULL DEFAULT 1 CHECK (quantity >= 0),
	location TEXT NOT NULL DEFAULT '',
	gifted_by TEXT NOT NULL DEFAULT '',
	purchase_date TEXT NOT NULL DEFAULT '',
	price_cents INTEGER,
	drink_from INTEGER,
	drink_until INTEGER,
	notes TEXT NOT NULL DEFAULT '',
	image_url TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_bottles_barcode ON bottles(barcode);
CREATE INDEX IF NOT EXISTS idx_bottles_color ON bottles(color);
CREATE INDEX IF NOT EXISTS idx_bottles_quantity ON bottles(quantity);
`
	if _, err := s.db.Exec(schema); err != nil {
		return err
	}

	// Backward-compatible migration if bottles existed before user_id was added
	hasUserID, err := s.columnExists("bottles", "user_id")
	if err != nil {
		return err
	}
	if !hasUserID {
		if _, err := s.db.Exec(`ALTER TABLE bottles ADD COLUMN user_id INTEGER NOT NULL DEFAULT 1`); err != nil {
			return fmt.Errorf("add user_id to bottles: %w", err)
		}
	}

	if _, err := s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_bottles_user_id ON bottles(user_id)`); err != nil {
		return err
	}
	if _, err := s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_bottles_user_barcode ON bottles(user_id, barcode)`); err != nil {
		return err
	}
	return nil
}

func (s *SQLiteStore) columnExists(table, column string) (bool, error) {
	rows, err := s.db.Query(fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return false, err
	}
	defer rows.Close()

	for rows.Next() {
		var cid int
		var name, colType string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

// --- Users & Auth ---

func (s *SQLiteStore) EnsureBootstrapAdmin(ctx context.Context, username, displayName, password string) (bool, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		return false, err
	}
	if count > 0 {
		return false, nil
	}

	username = normalizeUsername(username)
	if username == "" {
		username = "admin"
	}
	displayName = strings.TrimSpace(displayName)
	if displayName == "" {
		displayName = "Administrateur"
	}
	if _, err := s.CreateUser(ctx, username, displayName, password, model.RoleAdmin); err != nil {
		return false, err
	}
	return true, nil
}

func (s *SQLiteStore) CreateUser(ctx context.Context, username, displayName, password, role string) (model.User, error) {
	username = normalizeUsername(username)
	displayName = strings.TrimSpace(displayName)
	if username == "" {
		return model.User{}, fmt.Errorf("%w: username is required", ErrInvalidInput)
	}
	if len(password) < 4 {
		return model.User{}, fmt.Errorf("%w: password must be at least 4 characters", ErrInvalidInput)
	}
	if displayName == "" {
		displayName = username
	}
	if role != model.RoleAdmin && role != model.RoleUser {
		role = model.RoleUser
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return model.User{}, fmt.Errorf("hash password: %w", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.ExecContext(ctx, `
INSERT INTO users (username, display_name, password_hash, role, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?)`,
		username, displayName, string(hash), role, now, now,
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return model.User{}, ErrUsernameTaken
		}
		return model.User{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return model.User{}, err
	}
	return s.GetUser(ctx, id)
}

func (s *SQLiteStore) Authenticate(ctx context.Context, username, password string) (model.User, error) {
	username = normalizeUsername(username)
	if username == "" || password == "" {
		return model.User{}, ErrUnauthorized
	}

	var u model.User
	var hash string
	err := s.db.QueryRowContext(ctx, `
SELECT id, username, display_name, password_hash, role, created_at, updated_at
FROM users WHERE username = ?`, username).Scan(
		&u.ID, &u.Username, &u.DisplayName, &hash, &u.Role, &u.CreatedAt, &u.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return model.User{}, ErrUnauthorized
	}
	if err != nil {
		return model.User{}, err
	}

	if err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)); err != nil {
		return model.User{}, ErrUnauthorized
	}
	return u, nil
}

func (s *SQLiteStore) GetUser(ctx context.Context, id int64) (model.User, error) {
	var u model.User
	err := s.db.QueryRowContext(ctx, `
SELECT u.id, u.username, u.display_name, u.role,
       COALESCE(SUM(b.quantity), 0) AS bottle_count,
       COUNT(b.id) AS ref_count,
       u.created_at, u.updated_at
FROM users u
LEFT JOIN bottles b ON b.user_id = u.id AND b.quantity > 0
WHERE u.id = ?
GROUP BY u.id`, id).Scan(
		&u.ID, &u.Username, &u.DisplayName, &u.Role,
		&u.BottleCount, &u.RefCount, &u.CreatedAt, &u.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return model.User{}, ErrNotFound
	}
	return u, err
}

func (s *SQLiteStore) ListUsers(ctx context.Context) ([]model.User, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT u.id, u.username, u.display_name, u.role,
       COALESCE(SUM(CASE WHEN b.quantity > 0 THEN b.quantity ELSE 0 END), 0) AS bottle_count,
       COUNT(CASE WHEN b.quantity > 0 THEN 1 END) AS ref_count,
       u.created_at, u.updated_at
FROM users u
LEFT JOIN bottles b ON b.user_id = u.id
GROUP BY u.id
ORDER BY CASE WHEN u.role = 'admin' THEN 0 ELSE 1 END, u.created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	users := make([]model.User, 0)
	for rows.Next() {
		var u model.User
		if err := rows.Scan(
			&u.ID, &u.Username, &u.DisplayName, &u.Role,
			&u.BottleCount, &u.RefCount, &u.CreatedAt, &u.UpdatedAt,
		); err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

func (s *SQLiteStore) UpdateUserPassword(ctx context.Context, id int64, newPassword string) error {
	if len(newPassword) < 4 {
		return fmt.Errorf("%w: password must be at least 4 characters", ErrInvalidInput)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.ExecContext(ctx, `UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`, string(hash), now, id)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *SQLiteStore) DeleteUser(ctx context.Context, id int64) error {
	u, err := s.GetUser(ctx, id)
	if err != nil {
		return err
	}
	if u.IsAdmin() {
		var adminCount int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE role = 'admin'`).Scan(&adminCount); err != nil {
			return err
		}
		if adminCount <= 1 {
			return ErrCannotDeleteAdmin
		}
	}

	// Delete user's bottles and user record
	if _, err := s.db.ExecContext(ctx, `DELETE FROM bottles WHERE user_id = ?`, id); err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *SQLiteStore) CreateAuthSession(ctx context.Context, userID int64, ttl time.Duration) (string, time.Time, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", time.Time{}, err
	}
	token := hex.EncodeToString(raw)
	now := time.Now().UTC()
	exp := now.Add(ttl)

	_, err := s.db.ExecContext(ctx, `
INSERT INTO auth_sessions (token, user_id, created_at, expires_at)
VALUES (?, ?, ?, ?)`, token, userID, now.Format(time.RFC3339), exp.Format(time.RFC3339))
	if err != nil {
		return "", time.Time{}, err
	}
	return token, exp, nil
}

func (s *SQLiteStore) GetUserByToken(ctx context.Context, token string) (model.User, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return model.User{}, ErrUnauthorized
	}

	var userID int64
	var expiresRaw string
	err := s.db.QueryRowContext(ctx, `SELECT user_id, expires_at FROM auth_sessions WHERE token = ?`, token).Scan(&userID, &expiresRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return model.User{}, ErrUnauthorized
	}
	if err != nil {
		return model.User{}, err
	}

	exp, err := time.Parse(time.RFC3339, expiresRaw)
	if err == nil && time.Now().UTC().After(exp) {
		_, _ = s.db.ExecContext(ctx, `DELETE FROM auth_sessions WHERE token = ?`, token)
		return model.User{}, ErrUnauthorized
	}

	u, err := s.GetUser(ctx, userID)
	if errors.Is(err, ErrNotFound) {
		return model.User{}, ErrUnauthorized
	}
	return u, err
}

func (s *SQLiteStore) DeleteAuthSession(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM auth_sessions WHERE token = ?`, token)
	return err
}

// --- Account Requests ---

func (s *SQLiteStore) CreateAccountRequest(ctx context.Context, name, desiredUsername, message string, webhookSent bool) (model.AccountRequest, error) {
	name = strings.TrimSpace(name)
	desiredUsername = normalizeUsername(desiredUsername)
	message = strings.TrimSpace(message)
	if name == "" {
		return model.AccountRequest{}, fmt.Errorf("%w: name is required", ErrInvalidInput)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	sentInt := 0
	if webhookSent {
		sentInt = 1
	}

	res, err := s.db.ExecContext(ctx, `
INSERT INTO account_requests (name, desired_username, message, status, webhook_sent, created_at)
VALUES (?, ?, ?, ?, ?, ?)`,
		name, desiredUsername, message, model.RequestStatusPending, sentInt, now,
	)
	if err != nil {
		return model.AccountRequest{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return model.AccountRequest{}, err
	}
	return model.AccountRequest{
		ID:              id,
		Name:            name,
		DesiredUsername: desiredUsername,
		Message:         message,
		Status:          model.RequestStatusPending,
		WebhookSent:     webhookSent,
		CreatedAt:       now,
	}, nil
}

func (s *SQLiteStore) ListAccountRequests(ctx context.Context) ([]model.AccountRequest, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, name, desired_username, message, status, webhook_sent, created_at
FROM account_requests
ORDER BY CASE WHEN status = 'pending' THEN 0 ELSE 1 END, id DESC
LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]model.AccountRequest, 0)
	for rows.Next() {
		var r model.AccountRequest
		var sent int
		if err := rows.Scan(&r.ID, &r.Name, &r.DesiredUsername, &r.Message, &r.Status, &sent, &r.CreatedAt); err != nil {
			return nil, err
		}
		r.WebhookSent = sent != 0
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *SQLiteStore) UpdateAccountRequestStatus(ctx context.Context, id int64, status string) error {
	if status != model.RequestStatusPending && status != model.RequestStatusApproved && status != model.RequestStatusRejected {
		return fmt.Errorf("%w: invalid status", ErrInvalidInput)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE account_requests SET status = ? WHERE id = ?`, status, id)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// --- Bottles (strictly isolated per userID) ---

func (s *SQLiteStore) ListBottles(ctx context.Context, userID int64, f model.BottleFilter) ([]model.Bottle, error) {
	where := []string{"user_id = ?"}
	args := []any{userID}

	if f.InStockOnly {
		where = append(where, "quantity > 0")
	}
	if c := strings.TrimSpace(f.Color); c != "" {
		where = append(where, "color = ?")
		args = append(args, c)
	}
	if reg := strings.TrimSpace(f.Region); reg != "" {
		where = append(where, "LOWER(TRIM(region)) = LOWER(?)")
		args = append(args, reg)
	}
	if prod := strings.TrimSpace(f.Producer); prod != "" {
		where = append(where, "LOWER(TRIM(producer)) = LOWER(?)")
		args = append(args, prod)
	}
	if loc := strings.TrimSpace(f.Location); loc != "" {
		where = append(where, "LOWER(TRIM(location)) = LOWER(?)")
		args = append(args, loc)
	}
	if gifted := strings.TrimSpace(f.GiftedBy); gifted != "" {
		where = append(where, "LOWER(TRIM(gifted_by)) = LOWER(?)")
		args = append(args, gifted)
	}
	if f.Vintage != nil {
		where = append(where, "vintage = ?")
		args = append(args, *f.Vintage)
	}
	if f.ReadyToDrink {
		currentYear := time.Now().Year()
		where = append(where, "((drink_from IS NOT NULL OR drink_until IS NOT NULL) AND (drink_from IS NULL OR drink_from <= ?) AND (drink_until IS NULL OR drink_until >= ?))")
		args = append(args, currentYear, currentYear)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		like := "%" + q + "%"
		where = append(where, `(
			name LIKE ? OR
			display_name LIKE ? OR
			producer LIKE ? OR
			region LIKE ? OR
			location LIKE ? OR
			gifted_by LIKE ? OR
			barcode LIKE ? OR
			notes LIKE ? OR
			CAST(vintage AS TEXT) LIKE ?
		)`)
		for range 9 {
			args = append(args, like)
		}
	}

	orderBy := "CASE WHEN quantity > 0 THEN 0 ELSE 1 END, updated_at DESC, id DESC"
	switch strings.TrimSpace(f.Sort) {
	case "name":
		orderBy = "CASE WHEN quantity > 0 THEN 0 ELSE 1 END, LOWER(COALESCE(NULLIF(TRIM(display_name), ''), name)) ASC, id DESC"
	case "vintage_asc":
		orderBy = "CASE WHEN quantity > 0 THEN 0 ELSE 1 END, CASE WHEN vintage IS NULL THEN 1 ELSE 0 END, vintage ASC, id DESC"
	case "vintage_desc":
		orderBy = "CASE WHEN quantity > 0 THEN 0 ELSE 1 END, CASE WHEN vintage IS NULL THEN 1 ELSE 0 END, vintage DESC, id DESC"
	case "drink_until":
		orderBy = "CASE WHEN quantity > 0 THEN 0 ELSE 1 END, CASE WHEN drink_until IS NULL THEN 1 ELSE 0 END, drink_until ASC, id DESC"
	case "quantity_desc":
		orderBy = "CASE WHEN quantity > 0 THEN 0 ELSE 1 END, quantity DESC, updated_at DESC, id DESC"
	}

	query := `
SELECT id, user_id, barcode, name, display_name, producer, color, region, vintage,
       quantity, location, gifted_by, purchase_date, price_cents,
       drink_from, drink_until, notes, image_url, created_at, updated_at
FROM bottles WHERE ` + strings.Join(where, " AND ") + `
ORDER BY ` + orderBy

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	bottles := make([]model.Bottle, 0)
	for rows.Next() {
		b, err := scanBottle(rows)
		if err != nil {
			return nil, err
		}
		bottles = append(bottles, b)
	}
	return bottles, rows.Err()
}

func (s *SQLiteStore) ListAvailableFilters(ctx context.Context, userID int64, inStockOnly bool) (model.AvailableFilters, error) {
	out := model.AvailableFilters{
		Colors:    []string{},
		Regions:   []string{},
		Producers: []string{},
		Locations: []string{},
		GiftedBy:  []string{},
		Vintages:  []int{},
	}

	stockClause := ""
	if inStockOnly {
		stockClause = " AND quantity > 0"
	}

	// Colors (in canonical order)
	colorSet := make(map[string]bool)
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT color FROM bottles WHERE user_id = ?`+stockClause+` AND TRIM(color) != ''`, userID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			_ = rows.Close()
			return out, err
		}
		colorSet[c] = true
	}
	_ = rows.Close()
	for _, ordered := range []string{model.ColorRed, model.ColorWhite, model.ColorRose, model.ColorSparkling, model.ColorSweet} {
		if colorSet[ordered] {
			out.Colors = append(out.Colors, ordered)
		}
	}

	// Regions (deduplicated case-insensitively, sorted alphabetically)
	rows, err = s.db.QueryContext(ctx, `
SELECT MIN(TRIM(region)) AS label
FROM bottles
WHERE user_id = ?`+stockClause+` AND TRIM(region) != ''
GROUP BY LOWER(TRIM(region))
ORDER BY LOWER(TRIM(region)) ASC`, userID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var reg string
		if err := rows.Scan(&reg); err != nil {
			_ = rows.Close()
			return out, err
		}
		out.Regions = append(out.Regions, reg)
	}
	_ = rows.Close()

	// Locations (deduplicated case-insensitively, sorted alphabetically)
	rows, err = s.db.QueryContext(ctx, `
SELECT MIN(TRIM(location)) AS label
FROM bottles
WHERE user_id = ?`+stockClause+` AND TRIM(location) != ''
GROUP BY LOWER(TRIM(location))
ORDER BY LOWER(TRIM(location)) ASC`, userID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var loc string
		if err := rows.Scan(&loc); err != nil {
			_ = rows.Close()
			return out, err
		}
		out.Locations = append(out.Locations, loc)
	}
	_ = rows.Close()

	// Producers (deduplicated case-insensitively, sorted alphabetically)
	rows, err = s.db.QueryContext(ctx, `
SELECT MIN(TRIM(producer)) AS label
FROM bottles
WHERE user_id = ?`+stockClause+` AND TRIM(producer) != ''
GROUP BY LOWER(TRIM(producer))
ORDER BY LOWER(TRIM(producer)) ASC`, userID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var prod string
		if err := rows.Scan(&prod); err != nil {
			_ = rows.Close()
			return out, err
		}
		out.Producers = append(out.Producers, prod)
	}
	_ = rows.Close()

	// Gifted by (deduplicated case-insensitively, sorted alphabetically)
	rows, err = s.db.QueryContext(ctx, `
SELECT MIN(TRIM(gifted_by)) AS label
FROM bottles
WHERE user_id = ?`+stockClause+` AND TRIM(gifted_by) != ''
GROUP BY LOWER(TRIM(gifted_by))
ORDER BY LOWER(TRIM(gifted_by)) ASC`, userID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var g string
		if err := rows.Scan(&g); err != nil {
			_ = rows.Close()
			return out, err
		}
		out.GiftedBy = append(out.GiftedBy, g)
	}
	_ = rows.Close()

	// Vintages (sorted descending)
	rows, err = s.db.QueryContext(ctx, `
SELECT DISTINCT vintage
FROM bottles
WHERE user_id = ?`+stockClause+` AND vintage IS NOT NULL
ORDER BY vintage DESC`, userID)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			_ = rows.Close()
			return out, err
		}
		out.Vintages = append(out.Vintages, v)
	}
	_ = rows.Close()

	// Ready to drink now
	currentYear := time.Now().Year()
	var readyCount int
	err = s.db.QueryRowContext(ctx, `
SELECT COUNT(*)
FROM bottles
WHERE user_id = ?`+stockClause+`
  AND (drink_from IS NOT NULL OR drink_until IS NOT NULL)
  AND (drink_from IS NULL OR drink_from <= ?)
  AND (drink_until IS NULL OR drink_until >= ?)`, userID, currentYear, currentYear).Scan(&readyCount)
	if err != nil {
		return out, err
	}
	out.HasReadyToDrink = readyCount > 0

	return out, nil
}

func (s *SQLiteStore) GetBottle(ctx context.Context, userID, id int64) (model.Bottle, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, user_id, barcode, name, display_name, producer, color, region, vintage,
       quantity, location, gifted_by, purchase_date, price_cents,
       drink_from, drink_until, notes, image_url, created_at, updated_at
FROM bottles WHERE id = ? AND user_id = ?`, id, userID)

	b, err := scanBottle(row)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Bottle{}, ErrNotFound
	}
	return b, err
}

func (s *SQLiteStore) FindByBarcode(ctx context.Context, userID int64, barcode string) ([]model.Bottle, error) {
	barcode = strings.TrimSpace(barcode)
	if barcode == "" {
		return []model.Bottle{}, nil
	}

	rows, err := s.db.QueryContext(ctx, `
SELECT id, user_id, barcode, name, display_name, producer, color, region, vintage,
       quantity, location, gifted_by, purchase_date, price_cents,
       drink_from, drink_until, notes, image_url, created_at, updated_at
FROM bottles
WHERE user_id = ? AND barcode = ?
ORDER BY CASE WHEN quantity > 0 THEN 0 ELSE 1 END, vintage DESC, updated_at DESC`, userID, barcode)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	bottles := make([]model.Bottle, 0)
	for rows.Next() {
		b, err := scanBottle(rows)
		if err != nil {
			return nil, err
		}
		bottles = append(bottles, b)
	}
	return bottles, rows.Err()
}

func (s *SQLiteStore) CreateBottle(ctx context.Context, userID int64, b model.Bottle) (model.Bottle, error) {
	b = normalizeBottle(b)
	b.UserID = userID
	if err := validateBottle(b); err != nil {
		return model.Bottle{}, err
	}

	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.ExecContext(ctx, `
INSERT INTO bottles (
	user_id, barcode, name, display_name, producer, color, region, vintage,
	quantity, location, gifted_by, purchase_date, price_cents,
	drink_from, drink_until, notes, image_url, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		userID, b.Barcode, b.Name, b.DisplayName, b.Producer, b.Color, b.Region, nullableInt(b.Vintage),
		b.Quantity, b.Location, b.GiftedBy, b.PurchaseDate, nullableInt(b.PriceCents),
		nullableInt(b.DrinkFrom), nullableInt(b.DrinkUntil), b.Notes, b.ImageURL, now, now,
	)
	if err != nil {
		return model.Bottle{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return model.Bottle{}, err
	}
	return s.GetBottle(ctx, userID, id)
}

func (s *SQLiteStore) UpdateBottle(ctx context.Context, userID, id int64, b model.Bottle) (model.Bottle, error) {
	b = normalizeBottle(b)
	if err := validateBottle(b); err != nil {
		return model.Bottle{}, err
	}

	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.ExecContext(ctx, `
UPDATE bottles SET
	barcode = ?, name = ?, display_name = ?, producer = ?, color = ?, region = ?,
	vintage = ?, quantity = ?, location = ?, gifted_by = ?, purchase_date = ?,
	price_cents = ?, drink_from = ?, drink_until = ?, notes = ?, image_url = ?, updated_at = ?
WHERE id = ? AND user_id = ?`,
		b.Barcode, b.Name, b.DisplayName, b.Producer, b.Color, b.Region,
		nullableInt(b.Vintage), b.Quantity, b.Location, b.GiftedBy, b.PurchaseDate,
		nullableInt(b.PriceCents), nullableInt(b.DrinkFrom), nullableInt(b.DrinkUntil),
		b.Notes, b.ImageURL, now, id, userID,
	)
	if err != nil {
		return model.Bottle{}, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return model.Bottle{}, err
	}
	if affected == 0 {
		return model.Bottle{}, ErrNotFound
	}
	return s.GetBottle(ctx, userID, id)
}

func (s *SQLiteStore) AdjustQuantity(ctx context.Context, userID, id int64, delta int) (model.Bottle, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.ExecContext(ctx, `
UPDATE bottles
SET quantity = MAX(0, quantity + ?), updated_at = ?
WHERE id = ? AND user_id = ?`, delta, now, id, userID)
	if err != nil {
		return model.Bottle{}, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return model.Bottle{}, err
	}
	if affected == 0 {
		return model.Bottle{}, ErrNotFound
	}
	return s.GetBottle(ctx, userID, id)
}

func (s *SQLiteStore) DeleteBottle(ctx context.Context, userID, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM bottles WHERE id = ? AND user_id = ?`, id, userID)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanBottle(r rowScanner) (model.Bottle, error) {
	var b model.Bottle
	var vintage, priceCents, drinkFrom, drinkUntil sql.NullInt64

	err := r.Scan(
		&b.ID, &b.UserID, &b.Barcode, &b.Name, &b.DisplayName, &b.Producer, &b.Color, &b.Region, &vintage,
		&b.Quantity, &b.Location, &b.GiftedBy, &b.PurchaseDate, &priceCents,
		&drinkFrom, &drinkUntil, &b.Notes, &b.ImageURL, &b.CreatedAt, &b.UpdatedAt,
	)
	if err != nil {
		return model.Bottle{}, err
	}
	b.Vintage = fromNullInt(vintage)
	b.PriceCents = fromNullInt(priceCents)
	b.DrinkFrom = fromNullInt(drinkFrom)
	b.DrinkUntil = fromNullInt(drinkUntil)
	return b, nil
}

func normalizeUsername(u string) string {
	return strings.ToLower(strings.TrimSpace(u))
}

func normalizeBottle(b model.Bottle) model.Bottle {
	b.Barcode = strings.TrimSpace(b.Barcode)
	b.Name = strings.TrimSpace(b.Name)
	b.DisplayName = strings.TrimSpace(b.DisplayName)
	b.Producer = strings.TrimSpace(b.Producer)
	b.Color = strings.ToLower(strings.TrimSpace(b.Color))
	if b.Color == "" {
		b.Color = model.ColorRed
	}
	b.Region = strings.TrimSpace(b.Region)
	b.Location = strings.TrimSpace(b.Location)
	b.GiftedBy = strings.TrimSpace(b.GiftedBy)
	b.PurchaseDate = strings.TrimSpace(b.PurchaseDate)
	b.Notes = strings.TrimSpace(b.Notes)
	b.ImageURL = strings.TrimSpace(b.ImageURL)
	return b
}

func validateBottle(b model.Bottle) error {
	if b.Name == "" {
		return fmt.Errorf("%w: name is required", ErrInvalidInput)
	}
	if b.Quantity < 0 {
		return fmt.Errorf("%w: quantity must be >= 0", ErrInvalidInput)
	}
	if !model.ValidColor(b.Color) {
		return fmt.Errorf("%w: unsupported color %q", ErrInvalidInput, b.Color)
	}
	return nil
}

func nullableInt(p *int) sql.NullInt64 {
	if p == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: int64(*p), Valid: true}
}

func fromNullInt(n sql.NullInt64) *int {
	if !n.Valid {
		return nil
	}
	v := int(n.Int64)
	return &v
}
