package httpapi

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	authPasswordMinBytes = 12
	authPasswordMaxBytes = 1024
	passwordHashRounds   = 600_000
	sessionCookieName    = "notes_core_session"
	sessionLifetime      = 12 * time.Hour
	loginWindow          = 15 * time.Minute
	loginMaxAttempts     = 5
)

type authManager struct {
	passwordSalt []byte
	passwordHash []byte

	mu             sync.Mutex
	sessions       map[[32]byte]time.Time
	loginAttempts  map[string]loginAttemptWindow
}

type loginAttemptWindow struct {
	started  time.Time
	attempts int
}

func newAuthManager(password string) (*authManager, error) {
	passwordBytes := []byte(password)
	if len(passwordBytes) < authPasswordMinBytes || len(passwordBytes) > authPasswordMaxBytes {
		return nil, fmt.Errorf("NOTES_AUTH_PASSWORD must contain between %d and %d bytes", authPasswordMinBytes, authPasswordMaxBytes)
	}

	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, fmt.Errorf("generate password salt: %w", err)
	}

	return &authManager{
		passwordSalt:  salt,
		passwordHash:  derivePasswordKey(passwordBytes, salt),
		sessions:      make(map[[32]byte]time.Time),
		loginAttempts: make(map[string]loginAttemptWindow),
	}, nil
}

// derivePasswordKey implements PBKDF2-HMAC-SHA256 for one 32-byte block.
// The salt is generated once at startup and the derived key is kept in memory.
func derivePasswordKey(password, salt []byte) []byte {
	mac := hmac.New(sha256.New, password)
	var blockIndex [4]byte
	binary.BigEndian.PutUint32(blockIndex[:], 1)
	_, _ = mac.Write(salt)
	_, _ = mac.Write(blockIndex[:])

	u := mac.Sum(nil)
	derived := append([]byte(nil), u...)
	for round := 1; round < passwordHashRounds; round++ {
		mac.Reset()
		_, _ = mac.Write(u)
		u = mac.Sum(nil)
		for i := range derived {
			derived[i] ^= u[i]
		}
	}
	return derived
}

func (a *authManager) verifyPassword(password string) bool {
	if len(password) > authPasswordMaxBytes {
		return false
	}
	candidate := derivePasswordKey([]byte(password), a.passwordSalt)
	return subtle.ConstantTimeCompare(candidate, a.passwordHash) == 1
}

func (a *authManager) allowLoginAttempt(remoteAddr string, now time.Time) bool {
	key := loginClientKey(remoteAddr)

	a.mu.Lock()
	defer a.mu.Unlock()

	window, exists := a.loginAttempts[key]
	if !exists || !now.Before(window.started.Add(loginWindow)) {
		window = loginAttemptWindow{started: now}
	}
	if window.attempts >= loginMaxAttempts {
		a.loginAttempts[key] = window
		return false
	}
	window.attempts++
	a.loginAttempts[key] = window
	return true
}

func (a *authManager) resetLoginAttempts(remoteAddr string) {
	a.mu.Lock()
	delete(a.loginAttempts, loginClientKey(remoteAddr))
	a.mu.Unlock()
}

func loginClientKey(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err == nil && host != "" {
		return host
	}
	if strings.TrimSpace(remoteAddr) == "" {
		return "unknown"
	}
	return remoteAddr
}

func (a *authManager) createSession(w http.ResponseWriter, r *http.Request) error {
	rawToken := make([]byte, 32)
	if _, err := rand.Read(rawToken); err != nil {
		return fmt.Errorf("generate session token: %w", err)
	}
	tokenHash := sha256.Sum256(rawToken)
	now := time.Now()

	a.mu.Lock()
	for key, expiresAt := range a.sessions {
		if !now.Before(expiresAt) {
			delete(a.sessions, key)
		}
	}
	a.sessions[tokenHash] = now.Add(sessionLifetime)
	a.mu.Unlock()

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    base64.RawURLEncoding.EncodeToString(rawToken),
		Path:     "/",
		HttpOnly: true,
		Secure:   requestIsHTTPS(r),
		SameSite: http.SameSiteStrictMode,
		Expires:  now.Add(sessionLifetime),
		MaxAge:   int(sessionLifetime.Seconds()),
	})
	return nil
}

func requestIsHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

func (a *authManager) authenticated(r *http.Request) bool {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		return false
	}
	rawToken, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil || len(rawToken) != 32 {
		return false
	}

	tokenHash := sha256.Sum256(rawToken)
	now := time.Now()

	a.mu.Lock()
	expiresAt, exists := a.sessions[tokenHash]
	if exists && !now.Before(expiresAt) {
		delete(a.sessions, tokenHash)
		exists = false
	}
	a.mu.Unlock()

	return exists
}

func (a *authManager) revokeSession(r *http.Request) {
	cookie, err := r.Cookie(sessionCookieName)
	if err == nil {
		if rawToken, decodeErr := base64.RawURLEncoding.DecodeString(cookie.Value); decodeErr == nil && len(rawToken) == 32 {
			tokenHash := sha256.Sum256(rawToken)
			a.mu.Lock()
			delete(a.sessions, tokenHash)
			a.mu.Unlock()
		}
	}
}

func (a *authManager) refreshSession(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		return
	}
	rawToken, err := base64.RawURLEncoding.DecodeString(cookie.Value)
	if err != nil || len(rawToken) != 32 {
		return
	}
	tokenHash := sha256.Sum256(rawToken)
	now := time.Now()

	a.mu.Lock()
	expiresAt, exists := a.sessions[tokenHash]
	if exists && now.Before(expiresAt) {
		a.sessions[tokenHash] = now.Add(sessionLifetime)
	} else {
		exists = false
		if expiresAt, exists = a.sessions[tokenHash]; exists && !now.Before(expiresAt) {
			delete(a.sessions, tokenHash)
		}
	}
	a.mu.Unlock()
	if !exists {
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    cookie.Value,
		Path:     "/",
		HttpOnly: true,
		Secure:   requestIsHTTPS(r),
		SameSite: http.SameSiteStrictMode,
		Expires:  now.Add(sessionLifetime),
		MaxAge:   int(sessionLifetime.Seconds()),
	})
}

func (a *authManager) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   requestIsHTTPS(r),
		SameSite: http.SameSiteStrictMode,
		Expires:  time.Unix(1, 0),
		MaxAge:   -1,
	})
}

func (a *authManager) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") ||
			r.URL.Path == "/api/health" ||
			r.URL.Path == "/api/auth/status" ||
			r.URL.Path == "/api/auth/login" {
			next.ServeHTTP(w, r)
			return
		}

		w.Header().Set("Cache-Control", "no-store")
		if !a.authenticated(r) {
			writeError(w, http.StatusUnauthorized, "unauthorized", "Authentication required")
			return
		}
		if !isSafeHTTPMethod(r.Method) && !sameOriginRequest(r) {
			writeError(w, http.StatusForbidden, "csrf_rejected", "Request origin is not allowed")
			return
		}
		a.refreshSession(w, r)
		next.ServeHTTP(w, r)
	})
}

func isSafeHTTPMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	default:
		return false
	}
}

func sameOriginRequest(r *http.Request) bool {
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site") {
		return false
	}

	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		origin = strings.TrimSpace(r.Header.Get("Referer"))
	}
	if origin == "" {
		return true
	}

	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return false
	}
	return strings.EqualFold(parsed.Host, r.Host)
}

func (s *Server) authStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	enabled := s.auth != nil
	writeJSON(w, http.StatusOK, map[string]bool{
		"enabled":       enabled,
		"authenticated": !enabled || s.auth.authenticated(r),
	})
}

func (s *Server) authLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.auth == nil {
		writeError(w, http.StatusNotFound, "auth_disabled", "Authentication is not enabled")
		return
	}

	if !s.auth.allowLoginAttempt(r.RemoteAddr, time.Now()) {
		w.Header().Set("Retry-After", strconv.Itoa(int(loginWindow.Seconds())))
		writeError(w, http.StatusTooManyRequests, "login_rate_limited", "Too many login attempts; try again in 15 minutes")
		return
	}

	var input struct {
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	if !s.auth.verifyPassword(input.Password) {
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "Invalid password")
		return
	}

	s.auth.resetLoginAttempts(r.RemoteAddr)
	if err := s.auth.createSession(w, r); err != nil {
		writeError(w, http.StatusInternalServerError, "session_creation_failed", "Could not create an authenticated session")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) authLogout(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.auth == nil {
		writeError(w, http.StatusNotFound, "auth_disabled", "Authentication is not enabled")
		return
	}
	s.auth.revokeSession(r)
	s.auth.clearSessionCookie(w, r)
	w.WriteHeader(http.StatusNoContent)
}
