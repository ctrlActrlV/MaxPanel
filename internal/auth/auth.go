package auth

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	pbkdf2Iterations = 600000
	pbkdf2KeyLen     = 32
	saltLen          = 16
	sessionTTL       = 12 * time.Hour
	totpPeriod       = 30
	totpDigits       = 6
)

// HashPassword derives a PBKDF2-HMAC-SHA256 password hash using only the Go stdlib.
func HashPassword(password string) (string, error) {
	if utf8.RuneCountInString(password) < 12 || len(password) > 1024 {
		return "", errors.New("password must be at least 12 characters and at most 1024 bytes")
	}
	salt := make([]byte, saltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	dk, err := pbkdf2.Key(sha256.New, password, salt, pbkdf2Iterations, pbkdf2KeyLen)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("pbkdf2_sha256$%d$%s$%s",
		pbkdf2Iterations,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(dk),
	), nil
}

// VerifyPassword checks a password against a stored PBKDF2-HMAC-SHA256 hash.
func VerifyPassword(password, encoded string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2_sha256" {
		return false
	}
	iter, err := strconv.Atoi(parts[1])
	if err != nil || iter < 10000 || iter > 2000000 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil {
		return false
	}
	if len(expected) != pbkdf2KeyLen || len(salt) != saltLen {
		return false
	}
	dk, err := pbkdf2.Key(sha256.New, password, salt, iter, pbkdf2KeyLen)
	return err == nil && subtle.ConstantTimeCompare(dk, expected) == 1
}

// GenerateTOTPSecret creates a 20-byte base32-encoded TOTP secret.
func GenerateTOTPSecret() (string, error) {
	buf := make([]byte, 20)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf), nil
}

// BuildOTPAuthURI builds a standard otpauth:// URI for authenticator apps.
func BuildOTPAuthURI(issuer, account, secret string) string {
	label := url.PathEscape(issuer + ":" + account)
	q := url.Values{}
	q.Set("secret", secret)
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", strconv.Itoa(totpDigits))
	q.Set("period", strconv.Itoa(totpPeriod))
	return fmt.Sprintf("otpauth://totp/%s?%s", label, q.Encode())
}

// VerifyTOTP validates a 6-digit RFC 6238 TOTP code with +/- 1 time step skew.
func VerifyTOTP(secret, code string, now time.Time) bool {
	_, ok := TOTPStep(secret, code, now)
	return ok
}

// TOTPStep returns the counter to persist before authorizing a protected action.
func TOTPStep(secret, code string, now time.Time) (int64, bool) {
	code = strings.TrimSpace(code)
	if len(code) != totpDigits {
		return 0, false
	}
	clean := strings.ToUpper(strings.TrimSpace(secret))
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(clean)
	if err != nil || len(key) != 20 {
		return 0, false
	}
	step := now.Unix() / totpPeriod
	for delta := int64(1); delta >= -1; delta-- {
		expected := generateTOTPCode(key, uint64(step+delta))
		if subtle.ConstantTimeCompare([]byte(code), []byte(expected)) == 1 {
			return step + delta, true
		}
	}
	return 0, false
}

func generateTOTPCode(key []byte, counter uint64) string {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], counter)
	mac := hmac.New(sha1.New, key)
	mac.Write(buf[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	binCode := (uint32(sum[offset])&0x7f)<<24 |
		(uint32(sum[offset+1])&0xff)<<16 |
		(uint32(sum[offset+2])&0xff)<<8 |
		(uint32(sum[offset+3]) & 0xff)
	otp := binCode % 1000000
	return fmt.Sprintf("%06d", otp)
}

type Session struct {
	Token     string
	Username  string
	ExpiresAt time.Time
}

type SessionManager struct {
	mu       sync.RWMutex
	sessions map[string]Session
}

func NewSessionManager() *SessionManager {
	return &SessionManager{
		sessions: make(map[string]Session),
	}
}

func (m *SessionManager) Create(username string) (Session, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return Session{}, err
	}
	s := Session{
		Token:     base64.RawURLEncoding.EncodeToString(buf),
		Username:  username,
		ExpiresAt: time.Now().UTC().Add(sessionTTL),
	}
	m.mu.Lock()
	m.pruneLocked(time.Now().UTC())
	if len(m.sessions) >= 32 {
		var oldest Session
		for _, other := range m.sessions {
			if oldest.Token == "" || other.ExpiresAt.Before(oldest.ExpiresAt) {
				oldest = other
			}
		}
		delete(m.sessions, oldest.Token)
	}
	m.sessions[s.Token] = s
	m.mu.Unlock()
	return s, nil
}

func (m *SessionManager) Validate(token string) (Session, bool) {
	if token == "" {
		return Session{}, false
	}
	m.mu.RLock()
	s, ok := m.sessions[token]
	m.mu.RUnlock()
	if !ok || time.Now().UTC().After(s.ExpiresAt) {
		if ok {
			m.Revoke(token)
		}
		return Session{}, false
	}
	return s, true
}

func (m *SessionManager) Revoke(token string) {
	m.mu.Lock()
	delete(m.sessions, token)
	m.mu.Unlock()
}

func (m *SessionManager) RevokeAll() {
	m.mu.Lock()
	m.sessions = make(map[string]Session)
	m.mu.Unlock()
}

func (m *SessionManager) pruneLocked(now time.Time) {
	for k, v := range m.sessions {
		if now.After(v.ExpiresAt) {
			delete(m.sessions, k)
		}
	}
}

type RateLimiter struct {
	mu       sync.Mutex
	attempts map[string][]time.Time
	limit    int
	window   time.Duration
}

func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	return &RateLimiter{
		attempts: make(map[string][]time.Time),
		limit:    limit,
		window:   window,
	}
}

func (r *RateLimiter) Allow(key string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	cutoff := now.Add(-r.window)
	if _, ok := r.attempts[key]; !ok && len(r.attempts) >= 2048 {
		for k, v := range r.attempts {
			if len(v) == 0 || !v[len(v)-1].After(cutoff) {
				delete(r.attempts, k)
			}
		}
		if len(r.attempts) >= 2048 {
			return false
		}
	}
	list := r.attempts[key]
	kept := list[:0]
	for _, ts := range list {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= r.limit {
		r.attempts[key] = kept
		return false
	}
	r.attempts[key] = append(kept, now)
	return true
}

func (r *RateLimiter) Reset(key string) {
	r.mu.Lock()
	delete(r.attempts, key)
	r.mu.Unlock()
}
