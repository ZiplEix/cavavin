package scan

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
	"time"

	"caveavin/backend/internal/model"
)

const (
	ModeAdd    = "add"
	ModeRemove = "remove"

	StatusWaiting = "waiting"
	StatusScanned = "scanned"

	defaultTTL = 10 * time.Minute
)

var (
	ErrSessionNotFound = errors.New("scan session not found")
	ErrSessionExpired  = errors.New("scan session expired")
	ErrInvalidMode     = errors.New("invalid scan mode")
)

type Session struct {
	ID        string               `json:"id"`
	UserID    int64                `json:"-"`
	Mode      string               `json:"mode"`
	Status    string               `json:"status"`
	ScanURL   string               `json:"scan_url"`
	Barcode   string               `json:"barcode,omitempty"`
	Lookup    *model.BarcodeLookup `json:"lookup,omitempty"`
	CreatedAt time.Time            `json:"created_at"`
	ExpiresAt time.Time            `json:"expires_at"`
}

type Manager struct {
	mu       sync.RWMutex
	sessions map[string]*Session
	ttl      time.Duration
}

func NewManager() *Manager {
	return &Manager{
		sessions: make(map[string]*Session),
		ttl:      defaultTTL,
	}
}

func (m *Manager) Create(userID int64, mode, baseURL string) (*Session, error) {
	if mode != ModeAdd && mode != ModeRemove {
		return nil, ErrInvalidMode
	}

	id := newToken(8)
	now := time.Now().UTC()
	sess := &Session{
		ID:        id,
		UserID:    userID,
		Mode:      mode,
		Status:    StatusWaiting,
		ScanURL:   baseURL + "/scan/" + id,
		CreatedAt: now,
		ExpiresAt: now.Add(m.ttl),
	}

	m.mu.Lock()
	m.pruneLocked(now)
	m.sessions[id] = sess
	m.mu.Unlock()

	cp := *sess
	return &cp, nil
}

func (m *Manager) Get(id string) (*Session, error) {
	now := time.Now().UTC()

	m.mu.RLock()
	sess, ok := m.sessions[id]
	if !ok {
		m.mu.RUnlock()
		return nil, ErrSessionNotFound
	}
	if now.After(sess.ExpiresAt) {
		m.mu.RUnlock()
		m.mu.Lock()
		delete(m.sessions, id)
		m.mu.Unlock()
		return nil, ErrSessionExpired
	}
	cp := *sess
	m.mu.RUnlock()
	return &cp, nil
}

func (m *Manager) Submit(id, barcode string, lookup *model.BarcodeLookup) (*Session, error) {
	now := time.Now().UTC()

	m.mu.Lock()
	defer m.mu.Unlock()

	sess, ok := m.sessions[id]
	if !ok {
		return nil, ErrSessionNotFound
	}
	if now.After(sess.ExpiresAt) {
		delete(m.sessions, id)
		return nil, ErrSessionExpired
	}

	sess.Status = StatusScanned
	sess.Barcode = barcode
	sess.Lookup = lookup
	cp := *sess
	return &cp, nil
}

func (m *Manager) pruneLocked(now time.Time) {
	for id, s := range m.sessions {
		if now.After(s.ExpiresAt) {
			delete(m.sessions, id)
		}
	}
}

func newToken(numBytes int) string {
	b := make([]byte, numBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
