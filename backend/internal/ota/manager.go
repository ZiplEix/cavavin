package ota

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const maxAPKSizeBytes = 100 << 20 // 100 MiB

var (
	ErrNoRelease    = errors.New("no release published")
	ErrInvalidInput = errors.New("invalid release input")
)

type ReleaseMeta struct {
	VersionCode int    `json:"version_code"`
	VersionName string `json:"version_name"`
	Changelog   string `json:"changelog"`
	SHA256      string `json:"sha256"`
	SizeBytes   int64  `json:"size_bytes"`
	PublishedAt string `json:"published_at"`
	APKURL      string `json:"apk_url,omitempty"`
}

type Manager struct {
	mu  sync.RWMutex
	dir string
}

func NewManager(dir string) (*Manager, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create releases dir: %w", err)
	}
	return &Manager{dir: dir}, nil
}

func (m *Manager) metaPath() string {
	return filepath.Join(m.dir, "latest.json")
}

func (m *Manager) APKPath() string {
	return filepath.Join(m.dir, "latest.apk")
}

func (m *Manager) Latest() (*ReleaseMeta, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	raw, err := os.ReadFile(m.metaPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNoRelease
	}
	if err != nil {
		return nil, err
	}

	var meta ReleaseMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, err
	}
	if _, err := os.Stat(m.APKPath()); err != nil {
		return nil, ErrNoRelease
	}
	return &meta, nil
}

func (m *Manager) SaveRelease(versionCode int, versionName, changelog string, apk io.Reader) (*ReleaseMeta, error) {
	versionName = strings.TrimSpace(versionName)
	changelog = strings.TrimSpace(changelog)
	if versionCode <= 0 {
		return nil, fmt.Errorf("%w: version_code must be > 0", ErrInvalidInput)
	}
	if versionName == "" {
		return nil, fmt.Errorf("%w: version_name is required", ErrInvalidInput)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		return nil, err
	}

	tmpAPK, err := os.CreateTemp(m.dir, "upload-*.apk")
	if err != nil {
		return nil, err
	}
	tmpAPKPath := tmpAPK.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpAPKPath)
		}
	}()

	hasher := sha256.New()
	limited := io.LimitReader(apk, maxAPKSizeBytes+1)
	n, err := io.Copy(io.MultiWriter(tmpAPK, hasher), limited)
	if closeErr := tmpAPK.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return nil, fmt.Errorf("write apk: %w", err)
	}
	if n == 0 {
		return nil, fmt.Errorf("%w: apk file is empty", ErrInvalidInput)
	}
	if n > maxAPKSizeBytes {
		return nil, fmt.Errorf("%w: apk exceeds 100 MB limit", ErrInvalidInput)
	}

	meta := &ReleaseMeta{
		VersionCode: versionCode,
		VersionName: versionName,
		Changelog:   changelog,
		SHA256:      hex.EncodeToString(hasher.Sum(nil)),
		SizeBytes:   n,
		PublishedAt: time.Now().UTC().Format(time.RFC3339),
	}

	metaBytes, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return nil, err
	}

	tmpMeta, err := os.CreateTemp(m.dir, "meta-*.json")
	if err != nil {
		return nil, err
	}
	tmpMetaPath := tmpMeta.Name()
	if _, err := tmpMeta.Write(metaBytes); err != nil {
		_ = tmpMeta.Close()
		_ = os.Remove(tmpMetaPath)
		return nil, err
	}
	if err := tmpMeta.Close(); err != nil {
		_ = os.Remove(tmpMetaPath)
		return nil, err
	}

	if err := os.Rename(tmpAPKPath, m.APKPath()); err != nil {
		_ = os.Remove(tmpMetaPath)
		return nil, err
	}
	cleanupTmp = false

	if err := os.Rename(tmpMetaPath, m.metaPath()); err != nil {
		_ = os.Remove(tmpMetaPath)
		return nil, err
	}

	return meta, nil
}
