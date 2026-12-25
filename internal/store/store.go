package store

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

const maxAuditEntries = 200

type AdminUser struct {
	Username     string    `json:"username"`
	PasswordHash string    `json:"password_hash"`
	TOTPSecret   string    `json:"totp_secret,omitempty"`
	LastTOTPStep int64     `json:"last_totp_step,omitempty"`
	TOTPEnabled  bool      `json:"totp_enabled"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type AuditEntry struct {
	Timestamp time.Time `json:"timestamp"`
	Actor     string    `json:"actor"`
	IP        string    `json:"ip"`
	Action    string    `json:"action"`
	Target    string    `json:"target,omitempty"`
	Status    string    `json:"status"`
}

type State struct {
	SetupToken string       `json:"setup_token,omitempty"`
	Admin      *AdminUser   `json:"admin,omitempty"`
	Audit      []AuditEntry `json:"audit,omitempty"`
}

type Store struct {
	mu       sync.RWMutex
	filePath string
	state    State
}

// Refuse shared or redirected state before touching the lock or credentials.
func EnsurePrivate(dataDir string) error {
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return err
	}
	return checkPrivate(dataDir, true)
}

func checkPrivate(name string, directory bool) error {
	info, err := os.Lstat(name)
	if err != nil {
		return err
	}
	stat := info.Sys().(*syscall.Stat_t)
	if int(stat.Uid) != os.Geteuid() || info.Mode().Perm()&0077 != 0 ||
		(directory && !info.IsDir()) || (!directory && (!info.Mode().IsRegular() || stat.Nlink != 1)) {
		return errors.New("panel state must be private and owned by the service account. Check for links and use 0700 on the directory and 0600 on state.json")
	}
	return nil
}

func Open(dataDir string) (*Store, error) {
	if err := EnsurePrivate(dataDir); err != nil {
		return nil, err
	}
	s := &Store{
		filePath: filepath.Join(dataDir, "state.json"),
	}
	if err := s.load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if s.state.Admin == nil && s.state.SetupToken == "" {
		next := s.state
		next.SetupToken = rand.Text()
		if err := s.saveLocked(next); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func ReadToken(dataDir string) (string, error) {
	if err := checkPrivate(dataDir, true); err != nil {
		return "", err
	}
	s := Store{filePath: filepath.Join(dataDir, "state.json")}
	if err := s.load(); err != nil {
		return "", err
	}
	if s.state.Admin != nil {
		return "", nil
	}
	return s.state.SetupToken, nil
}

func (s *Store) CanSetup(token string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.canSetupLocked(token)
}

func (s *Store) canSetupLocked(token string) bool {
	return s.state.Admin == nil && token != "" && subtle.ConstantTimeCompare([]byte(token), []byte(s.state.SetupToken)) == 1
}

func (s *Store) CreateAdmin(token string, u AdminUser) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.canSetupLocked(token) {
		return errors.New("invalid or used setup token")
	}
	return s.saveAdminLocked(u)
}

func (s *Store) load() error {
	if err := checkPrivate(s.filePath, false); err != nil {
		return err
	}
	raw, err := os.ReadFile(s.filePath)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &s.state); err != nil {
		return err
	}
	if a := s.state.Admin; a != nil {
		if a.Username == "" || a.PasswordHash == "" || (a.TOTPEnabled && a.TOTPSecret == "") {
			return errors.New("incomplete administrator record")
		}
	} else if s.state.SetupToken == "" {
		return errors.New("incomplete state file, restore your backup")
	}
	return nil
}

// Commit in memory only after the complete replacement is on disk.
func (s *Store) saveLocked(next State) error {
	f, err := os.CreateTemp(filepath.Dir(s.filePath), ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(next)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(f.Name(), s.filePath); err != nil {
		return err
	}
	s.state = next
	if dir, err := os.Open(filepath.Dir(s.filePath)); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}

func (s *Store) HasAdmin() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state.Admin != nil && s.state.Admin.Username != "" && s.state.Admin.PasswordHash != ""
}

func (s *Store) GetAdmin() *AdminUser {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.state.Admin == nil {
		return nil
	}
	cp := *s.state.Admin
	return &cp
}

// Record successful verification under the state lock, including across restarts.
func (s *Store) ConsumeTOTP(admin AdminUser, step int64) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.state.Admin
	if current == nil || !current.TOTPEnabled || current.TOTPSecret != admin.TOTPSecret ||
		current.PasswordHash != admin.PasswordHash || step <= current.LastTOTPStep {
		return false, nil
	}
	updated := *current
	updated.LastTOTPStep = step
	next := s.state
	next.Admin = &updated
	if err := s.saveLocked(next); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) SaveAdmin(u AdminUser) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Admin == nil {
		return errors.New("admin missing")
	}
	return s.saveAdminLocked(u)
}

func (s *Store) saveAdminLocked(u AdminUser) error {
	now := time.Now().UTC()
	if u.CreatedAt.IsZero() {
		if s.state.Admin != nil && !s.state.Admin.CreatedAt.IsZero() {
			u.CreatedAt = s.state.Admin.CreatedAt
		} else {
			u.CreatedAt = now
		}
	}
	u.UpdatedAt = now
	next := s.state
	next.Admin = &u
	next.SetupToken = ""
	return s.saveLocked(next)
}

func (s *Store) AppendAudit(entry AuditEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if entry.Timestamp.IsZero() {
		entry.Timestamp = time.Now().UTC()
	}
	next := s.state
	next.Audit = append([]AuditEntry{entry}, s.state.Audit...)
	if len(next.Audit) > maxAuditEntries {
		next.Audit = next.Audit[:maxAuditEntries]
	}
	return s.saveLocked(next)
}

func (s *Store) ListAudit(limit int) []AuditEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 || limit > len(s.state.Audit) {
		limit = len(s.state.Audit)
	}
	out := make([]AuditEntry, limit)
	copy(out, s.state.Audit[:limit])
	return out
}
