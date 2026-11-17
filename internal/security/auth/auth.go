// Package auth provides a lightweight HMAC-SHA256 signed token system for
// Cerberus API authentication. It intentionally avoids external dependencies
// by using only the Go standard library.
//
// Token format (base64url-encoded JSON parts separated by "."):
//
//	header.payload.signature
//
// where signature = HMAC-SHA256(header + "." + payload, masterKey).
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// Role defines the user privilege level.
type Role string

const (
	RoleAdmin    Role = "admin"
	RoleOperator Role = "operator"
	RoleViewer   Role = "viewer"
)

const (
	defaultAdminUser  = "admin"
	defaultAdminPass  = "cerberus123" // overridden by CERBERUS_ADMIN_PASSWORD env var
	defaultTokenTTL   = 8 * time.Hour
	envAdminPassword  = "CERBERUS_ADMIN_PASSWORD"
	envSigningKey     = "CERBERUS_SIGNING_KEY"
)

var (
	ErrInvalidCredentials = errors.New("invalid username or password")
	ErrTokenExpired       = errors.New("token expired")
	ErrTokenInvalid       = errors.New("token invalid")
	ErrInsufficientRole   = errors.New("insufficient privileges")
)

// tokenHeader is the fixed header for every issued token.
type tokenHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
}

// tokenClaims carries the verified identity of the caller.
type tokenClaims struct {
	Sub      string `json:"sub"`  // username
	Role     Role   `json:"role"` // user role
	IssuedAt int64  `json:"iat"`  // unix timestamp
	ExpiresAt int64 `json:"exp"` // unix timestamp
}

// Claims is the public view of a validated token.
type Claims struct {
	Username  string
	Role      Role
	IssuedAt  time.Time
	ExpiresAt time.Time
}

// --------------------------------------------------------------------------
// Manager
// --------------------------------------------------------------------------

// Manager handles credential verification and token lifecycle.
type Manager struct {
	mu         sync.RWMutex
	signingKey []byte
	users      map[string]userRecord // username -> record
	tokenTTL   time.Duration
}

type userRecord struct {
	passwordHash [32]byte
	role         Role
}

// NewManager creates a Manager initialised with the built-in admin account.
// Additional accounts can be added via AddUser.
func NewManager() *Manager {
	m := &Manager{
		users:    make(map[string]userRecord),
		tokenTTL: defaultTokenTTL,
	}
	m.signingKey = m.deriveSigningKey()

	// Bootstrap the admin account from env or default.
	adminPass := os.Getenv(envAdminPassword)
	if adminPass == "" {
		adminPass = defaultAdminPass
	}
	m.addUserLocked(defaultAdminUser, adminPass, RoleAdmin)
	m.addUserLocked("operator", "operator123", RoleOperator)
	m.addUserLocked("viewer", "viewer123", RoleViewer)
	return m
}

// AddUser registers (or overwrites) a user account.
func (m *Manager) AddUser(username, password string, role Role) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.addUserLocked(username, password, role)
}

func (m *Manager) addUserLocked(username, password string, role Role) {
	m.users[username] = userRecord{
		passwordHash: sha256.Sum256([]byte(password)),
		role:         role,
	}
}

// Login validates credentials and returns a signed token on success.
func (m *Manager) Login(username, password string) (string, error) {
	m.mu.RLock()
	rec, ok := m.users[username]
	m.mu.RUnlock()

	if !ok {
		return "", ErrInvalidCredentials
	}

	want := sha256.Sum256([]byte(password))
	if !hmac.Equal(rec.passwordHash[:], want[:]) {
		return "", ErrInvalidCredentials
	}

	return m.issueToken(username, rec.role)
}

// Validate parses and verifies a token string, returning its claims.
func (m *Manager) Validate(token string) (*Claims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, ErrTokenInvalid
	}

	// Verify signature
	message := parts[0] + "." + parts[1]
	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, ErrTokenInvalid
	}

	m.mu.RLock()
	key := m.signingKey
	m.mu.RUnlock()

	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(message))
	expected := mac.Sum(nil)

	if !hmac.Equal(sigBytes, expected) {
		return nil, ErrTokenInvalid
	}

	// Decode payload
	payloadJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, ErrTokenInvalid
	}
	var claims tokenClaims
	if err := json.Unmarshal(payloadJSON, &claims); err != nil {
		return nil, ErrTokenInvalid
	}

	if time.Now().Unix() > claims.ExpiresAt {
		return nil, ErrTokenExpired
	}

	return &Claims{
		Username:  claims.Sub,
		Role:      claims.Role,
		IssuedAt:  time.Unix(claims.IssuedAt, 0),
		ExpiresAt: time.Unix(claims.ExpiresAt, 0),
	}, nil
}

// RequireRole checks that the claims have at least the required role level.
func RequireRole(claims *Claims, required Role) error {
	if !roleAtLeast(claims.Role, required) {
		return ErrInsufficientRole
	}
	return nil
}

// roleAtLeast returns true when actual >= required (admin > operator > viewer).
func roleAtLeast(actual, required Role) bool {
	order := map[Role]int{RoleViewer: 0, RoleOperator: 1, RoleAdmin: 2}
	return order[actual] >= order[required]
}

// --------------------------------------------------------------------------
// Token issuance
// --------------------------------------------------------------------------

func (m *Manager) issueToken(username string, role Role) (string, error) {
	now := time.Now()

	hdr := tokenHeader{Alg: "HS256", Typ: "JWT"}
	hdrJSON, _ := json.Marshal(hdr)
	hdrEnc := base64.RawURLEncoding.EncodeToString(hdrJSON)

	payload := tokenClaims{
		Sub:       username,
		Role:      role,
		IssuedAt:  now.Unix(),
		ExpiresAt: now.Add(m.tokenTTL).Unix(),
	}
	payloadJSON, _ := json.Marshal(payload)
	payloadEnc := base64.RawURLEncoding.EncodeToString(payloadJSON)

	message := hdrEnc + "." + payloadEnc

	m.mu.RLock()
	key := m.signingKey
	m.mu.RUnlock()

	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(message))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))

	return message + "." + sig, nil
}

// --------------------------------------------------------------------------
// Signing key derivation
// --------------------------------------------------------------------------

func (m *Manager) deriveSigningKey() []byte {
	raw := os.Getenv(envSigningKey)
	if raw != "" {
		h := sha256.Sum256([]byte(raw))
		return h[:]
	}
	// Generate an ephemeral random key (sessions are lost on restart unless env
	// variable is set, which is the secure default for a first-run scenario).
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		// Fallback: deterministic but not cryptographically ideal.
		h := sha256.Sum256([]byte(fmt.Sprintf("cerberus-ephemeral-%d", time.Now().UnixNano())))
		return h[:]
	}
	return key
}
