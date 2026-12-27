package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"job-compass/internal/model"
	"job-compass/internal/store"
)

const (
	CookieName       = "jc_session"
	pbkdf2Iterations = 100_000
	pbkdf2SaltBytes  = 16
	pbkdf2KeyBytes   = 32
	defaultTTL       = 7 * 24 * time.Hour
)

var (
	ErrSetupAlreadyCompleted = errors.New("initial setup already completed")
	ErrInvalidCredentials    = errors.New("invalid email or password")
	ErrWeakInput             = errors.New("email and password (min 8 chars) are required")
)

type Config struct {
	Store         *store.Store
	SessionSecret string
	APIToken      string
	DisableAuth   bool
	SessionTTL    time.Duration
}

type Principal struct {
	UserID string `json:"userId,omitempty"`
	Email  string `json:"email"`
	Role   string `json:"role"`
	Method string `json:"method"`
}

type sessionClaims struct {
	UID   string `json:"uid"`
	Email string `json:"email"`
	Role  string `json:"role"`
	Exp   int64  `json:"exp"`
}

type Manager struct {
	store       *store.Store
	secret      []byte
	apiToken    string
	disableAuth bool
	ttl         time.Duration
	setupMu     sync.Mutex
}

func NewManager(cfg Config) (*Manager, error) {
	var secret []byte
	if strings.TrimSpace(cfg.SessionSecret) != "" {
		sum := sha256.Sum256([]byte(strings.TrimSpace(cfg.SessionSecret)))
		secret = sum[:]
	} else {
		secret = make([]byte, 32)
		if _, err := rand.Read(secret); err != nil {
			return nil, fmt.Errorf("generate session secret: %w", err)
		}
	}
	ttl := cfg.SessionTTL
	if ttl <= 0 {
		ttl = defaultTTL
	}
	return &Manager{
		store:       cfg.Store,
		secret:      secret,
		apiToken:    strings.TrimSpace(cfg.APIToken),
		disableAuth: cfg.DisableAuth,
		ttl:         ttl,
	}, nil
}

func (m *Manager) AuthRequired() bool {
	return !m.disableAuth
}

func (m *Manager) NeedsSetup(ctx context.Context) (bool, error) {
	if m.disableAuth || m.store == nil {
		return false, nil
	}
	count, err := m.store.CountUsers(ctx)
	if err != nil {
		return false, err
	}
	return count == 0, nil
}

func (m *Manager) BootstrapAdmin(ctx context.Context, email, password string) (bool, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || strings.TrimSpace(password) == "" {
		return false, nil
	}
	hash, err := HashPassword(password)
	if err != nil {
		return false, err
	}
	_, created, err := m.store.EnsureAdminUser(ctx, email, hash)
	return created, err
}

func (m *Manager) SetupFirstAdmin(ctx context.Context, email, password string) (model.User, error) {
	m.setupMu.Lock()
	defer m.setupMu.Unlock()

	if m.store == nil {
		return model.User{}, errors.New("store unavailable")
	}
	count, err := m.store.CountUsers(ctx)
	if err != nil {
		return model.User{}, err
	}
	if count > 0 {
		return model.User{}, ErrSetupAlreadyCompleted
	}
	email = strings.ToLower(strings.TrimSpace(email))
	if !strings.Contains(email, "@") || len(password) < 8 {
		return model.User{}, ErrWeakInput
	}
	hash, err := HashPassword(password)
	if err != nil {
		return model.User{}, err
	}
	return m.store.CreateUser(ctx, model.User{
		Email:        email,
		PasswordHash: hash,
		Role:         "admin",
	})
}

func (m *Manager) Login(ctx context.Context, email, password string) (model.User, error) {
	if m.store == nil {
		return model.User{}, ErrInvalidCredentials
	}
	u, err := m.store.GetUserByEmail(ctx, email)
	if err != nil {
		return model.User{}, ErrInvalidCredentials
	}
	if !VerifyPassword(password, u.PasswordHash) {
		return model.User{}, ErrInvalidCredentials
	}
	return u, nil
}

func (m *Manager) SignToken(user model.User, now time.Time) (string, error) {
	claims := sessionClaims{
		UID:   user.ID,
		Email: user.Email,
		Role:  user.Role,
		Exp:   now.Add(m.ttl).Unix(),
	}
	raw, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(raw)
	sig := m.signPayload(payload)
	return payload + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

func (m *Manager) VerifyToken(token string, now time.Time) (sessionClaims, bool) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return sessionClaims{}, false
	}
	gotSig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return sessionClaims{}, false
	}
	expectedSig := m.signPayload(parts[0])
	if !hmac.Equal(gotSig, expectedSig) {
		return sessionClaims{}, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return sessionClaims{}, false
	}
	var claims sessionClaims
	if err := json.Unmarshal(raw, &claims); err != nil {
		return sessionClaims{}, false
	}
	if claims.UID == "" || claims.Exp <= now.Unix() {
		return sessionClaims{}, false
	}
	return claims, true
}

func (m *Manager) signPayload(payload string) []byte {
	mac := hmac.New(sha256.New, m.secret)
	mac.Write([]byte(payload))
	return mac.Sum(nil)
}

func IsSecureRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	if r.TLS != nil {
		return true
	}
	proto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))
	return strings.EqualFold(proto, "https")
}

func (m *Manager) SetSessionCookie(w http.ResponseWriter, r *http.Request, user model.User) error {
	tok, err := m.SignToken(user, time.Now().UTC())
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    tok,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   IsSecureRequest(r),
		MaxAge:   int(m.ttl.Seconds()),
	})
	return nil
}

func (m *Manager) ClearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   IsSecureRequest(r),
		MaxAge:   -1,
		Expires:  time.Unix(0, 0).UTC(),
	})
}

func (m *Manager) AuthenticateRequest(r *http.Request) (Principal, bool) {
	if m.disableAuth {
		return Principal{Email: "local-dev", Role: "admin", Method: "disabled"}, true
	}
	if m.apiToken != "" {
		if tok := extractAPIToken(r); tok != "" && constantTimeStringEqual(tok, m.apiToken) {
			return Principal{Email: "api-token", Role: "admin", Method: "token"}, true
		}
	}
	cookie, err := r.Cookie(CookieName)
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		return Principal{}, false
	}
	claims, ok := m.VerifyToken(cookie.Value, time.Now().UTC())
	if !ok {
		return Principal{}, false
	}
	if m.store != nil {
		u, err := m.store.GetUserByID(r.Context(), claims.UID)
		if err != nil {
			return Principal{}, false
		}
		return Principal{UserID: u.ID, Email: u.Email, Role: u.Role, Method: "cookie"}, true
	}
	return Principal{UserID: claims.UID, Email: claims.Email, Role: claims.Role, Method: "cookie"}, true
}

func extractAPIToken(r *http.Request) string {
	if r == nil {
		return ""
	}
	if key := strings.TrimSpace(r.Header.Get("X-API-Key")); key != "" {
		return key
	}
	authz := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(authz) > 7 && strings.EqualFold(authz[:7], "Bearer ") {
		return strings.TrimSpace(authz[7:])
	}
	return ""
}

func constantTimeStringEqual(a, b string) bool {
	ha := sha256.Sum256([]byte(a))
	hb := sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(ha[:], hb[:]) == 1
}

// HashPassword generates a pure-stdlib PBKDF2-HMAC-SHA256 hash (100k iterations, 16B random salt).
func HashPassword(password string) (string, error) {
	if password == "" {
		return "", errors.New("password cannot be empty")
	}
	salt := make([]byte, pbkdf2SaltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("read random salt: %w", err)
	}
	dk := pbkdf2HMACSHA256([]byte(password), salt, pbkdf2Iterations, pbkdf2KeyBytes)
	return fmt.Sprintf("pbkdf2_sha256$%d$%s$%s",
		pbkdf2Iterations,
		hex.EncodeToString(salt),
		hex.EncodeToString(dk),
	), nil
}

func VerifyPassword(password, encoded string) bool {
	parts := strings.Split(strings.TrimSpace(encoded), "$")
	if len(parts) != 4 || parts[0] != "pbkdf2_sha256" {
		return false
	}
	iters, err := strconv.Atoi(parts[1])
	if err != nil || iters < 1000 {
		return false
	}
	salt, err := hex.DecodeString(parts[2])
	if err != nil || len(salt) == 0 {
		return false
	}
	expected, err := hex.DecodeString(parts[3])
	if err != nil || len(expected) == 0 {
		return false
	}
	got := pbkdf2HMACSHA256([]byte(password), salt, iters, len(expected))
	return subtle.ConstantTimeCompare(got, expected) == 1
}

func pbkdf2HMACSHA256(password, salt []byte, iter, keyLen int) []byte {
	const hLen = sha256.Size
	numBlocks := (keyLen + hLen - 1) / hLen
	out := make([]byte, 0, numBlocks*hLen)
	mac := hmac.New(sha256.New, password)
	u := make([]byte, hLen)
	t := make([]byte, hLen)
	var blockIdx [4]byte

	for block := 1; block <= numBlocks; block++ {
		binary.BigEndian.PutUint32(blockIdx[:], uint32(block))
		mac.Reset()
		mac.Write(salt)
		mac.Write(blockIdx[:])
		sum := mac.Sum(u[:0])
		copy(t, sum)

		for i := 2; i <= iter; i++ {
			mac.Reset()
			mac.Write(u)
			mac.Sum(u[:0])
			for j := 0; j < hLen; j++ {
				t[j] ^= u[j]
			}
		}
		out = append(out, t...)
	}
	return out[:keyLen]
}
