package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"caveavin/backend/internal/model"

	_ "modernc.org/sqlite"
)

var (
	ErrNotFound     = errors.New("bottle not found")
	ErrInvalidInput = errors.New("invalid input")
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
CREATE TABLE IF NOT EXISTS bottles (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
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
	_, err := s.db.Exec(schema)
	return err
}

func (s *SQLiteStore) ListBottles(ctx context.Context, f model.BottleFilter) ([]model.Bottle, error) {
	var where []string
	var args []any

	if f.InStockOnly {
		where = append(where, "quantity > 0")
	}
	if c := strings.TrimSpace(f.Color); c != "" {
		where = append(where, "color = ?")
		args = append(args, c)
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

	query := `
SELECT id, barcode, name, display_name, producer, color, region, vintage,
       quantity, location, gifted_by, purchase_date, price_cents,
       drink_from, drink_until, notes, image_url, created_at, updated_at
FROM bottles`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY CASE WHEN quantity > 0 THEN 0 ELSE 1 END, updated_at DESC, id DESC"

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

func (s *SQLiteStore) GetBottle(ctx context.Context, id int64) (model.Bottle, error) {
	row := s.db.QueryRowContext(ctx, `
SELECT id, barcode, name, display_name, producer, color, region, vintage,
       quantity, location, gifted_by, purchase_date, price_cents,
       drink_from, drink_until, notes, image_url, created_at, updated_at
FROM bottles WHERE id = ?`, id)

	b, err := scanBottle(row)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Bottle{}, ErrNotFound
	}
	return b, err
}

func (s *SQLiteStore) FindByBarcode(ctx context.Context, barcode string) ([]model.Bottle, error) {
	barcode = strings.TrimSpace(barcode)
	if barcode == "" {
		return []model.Bottle{}, nil
	}

	rows, err := s.db.QueryContext(ctx, `
SELECT id, barcode, name, display_name, producer, color, region, vintage,
       quantity, location, gifted_by, purchase_date, price_cents,
       drink_from, drink_until, notes, image_url, created_at, updated_at
FROM bottles
WHERE barcode = ?
ORDER BY CASE WHEN quantity > 0 THEN 0 ELSE 1 END, vintage DESC, updated_at DESC`, barcode)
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

func (s *SQLiteStore) CreateBottle(ctx context.Context, b model.Bottle) (model.Bottle, error) {
	b = normalizeBottle(b)
	if err := validateBottle(b); err != nil {
		return model.Bottle{}, err
	}

	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.ExecContext(ctx, `
INSERT INTO bottles (
	barcode, name, display_name, producer, color, region, vintage,
	quantity, location, gifted_by, purchase_date, price_cents,
	drink_from, drink_until, notes, image_url, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		b.Barcode, b.Name, b.DisplayName, b.Producer, b.Color, b.Region, nullableInt(b.Vintage),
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
	return s.GetBottle(ctx, id)
}

func (s *SQLiteStore) UpdateBottle(ctx context.Context, id int64, b model.Bottle) (model.Bottle, error) {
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
WHERE id = ?`,
		b.Barcode, b.Name, b.DisplayName, b.Producer, b.Color, b.Region,
		nullableInt(b.Vintage), b.Quantity, b.Location, b.GiftedBy, b.PurchaseDate,
		nullableInt(b.PriceCents), nullableInt(b.DrinkFrom), nullableInt(b.DrinkUntil),
		b.Notes, b.ImageURL, now, id,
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
	return s.GetBottle(ctx, id)
}

func (s *SQLiteStore) AdjustQuantity(ctx context.Context, id int64, delta int) (model.Bottle, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.ExecContext(ctx, `
UPDATE bottles
SET quantity = MAX(0, quantity + ?), updated_at = ?
WHERE id = ?`, delta, now, id)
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
	return s.GetBottle(ctx, id)
}

func (s *SQLiteStore) DeleteBottle(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM bottles WHERE id = ?`, id)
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
		&b.ID, &b.Barcode, &b.Name, &b.DisplayName, &b.Producer, &b.Color, &b.Region, &vintage,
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
