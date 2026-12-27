package auth

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"job-compass/internal/model"
	"job-compass/internal/store"
)

func openAuthTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "auth.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestPBKDF2HashAndVerify(t *testing.T) {
	h1, err := HashPassword("correct-horse-battery-staple")
	if err != nil {
		t.Fatalf("HashPassword 1: %v", err)
	}
	h2, err := HashPassword("correct-horse-battery-staple")
	if err != nil {
		t.Fatalf("HashPassword 2: %v", err)
	}
	if !strings.HasPrefix(h1, "pbkdf2_sha256$100000$") {
		t.Fatalf("unexpected hash prefix: %s", h1)
	}
	if h1 == h2 {
		t.Fatalf("expected unique random salt per hash")
	}
	if !VerifyPassword("correct-horse-battery-staple", h1) {
		t.Fatalf("expected password verification to pass")
	}
	if VerifyPassword("wrong-password", h1) {
		t.Fatalf("expected wrong password to fail")
	}
	if VerifyPassword("correct-horse-battery-staple", "pbkdf2_sha256$100000$bad$hash") {
		t.Fatalf("expected malformed hash to fail")
	}
}

func TestSetupLoginCookieAndToken(t *testing.T) {
	st := openAuthTestStore(t)
	mgr, err := NewManager(Config{
		Store:         st,
		SessionSecret: "test-signing-secret",
		APIToken:      "test-api-token-123",
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	ctx := context.Background()
	needs, err := mgr.NeedsSetup(ctx)
	if err != nil || !needs {
		t.Fatalf("expected NeedsSetup=true, got %v (err=%v)", needs, err)
	}

	user, err := mgr.SetupFirstAdmin(ctx, "admin@example.com", "strongpass123")
	if err != nil {
		t.Fatalf("SetupFirstAdmin: %v", err)
	}
	if _, err := mgr.SetupFirstAdmin(ctx, "other@example.com", "strongpass123"); !errors.Is(err, ErrSetupAlreadyCompleted) {
		t.Fatalf("expected ErrSetupAlreadyCompleted, got %v", err)
	}

	if _, err := mgr.Login(ctx, "admin@example.com", "wrong"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials, got %v", err)
	}
	if _, err := mgr.Login(ctx, "admin@example.com", "strongpass123"); err != nil {
		t.Fatalf("Login failed: %v", err)
	}

	// Cookie flags over HTTP vs HTTPS (X-Forwarded-Proto / TLS)
	recHTTP := httptest.NewRecorder()
	reqHTTP := httptest.NewRequest(http.MethodPost, "http://localhost/api/v1/auth/login", nil)
	if err := mgr.SetSessionCookie(recHTTP, reqHTTP, user); err != nil {
		t.Fatalf("SetSessionCookie HTTP: %v", err)
	}
	cookies := recHTTP.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode || cookies[0].Secure {
		t.Fatalf("unexpected HTTP cookie attributes: %+v", cookies)
	}

	recHTTPS := httptest.NewRecorder()
	reqHTTPS := httptest.NewRequest(http.MethodPost, "http://example.com/api/v1/auth/login", nil)
	reqHTTPS.Header.Set("X-Forwarded-Proto", "https")
	if err := mgr.SetSessionCookie(recHTTPS, reqHTTPS, user); err != nil {
		t.Fatalf("SetSessionCookie HTTPS proxy: %v", err)
	}
	if !recHTTPS.Result().Cookies()[0].Secure {
		t.Fatalf("expected Secure=true when X-Forwarded-Proto=https")
	}

	reqTLS := httptest.NewRequest(http.MethodPost, "https://example.com/api/v1/auth/login", nil)
	reqTLS.TLS = &tls.ConnectionState{}
	if !IsSecureRequest(reqTLS) {
		t.Fatalf("expected IsSecureRequest=true for TLS request")
	}

	// Authenticate with cookie
	authReq := httptest.NewRequest(http.MethodGet, "/api/v1/jobs", nil)
	authReq.AddCookie(cookies[0])
	p, ok := mgr.AuthenticateRequest(authReq)
	if !ok || p.Method != "cookie" || p.Email != "admin@example.com" {
		t.Fatalf("expected cookie auth to succeed, got ok=%v principal=%+v", ok, p)
	}

	// Tampered cookie fails
	tampered := *cookies[0]
	tampered.Value += "tamper"
	badReq := httptest.NewRequest(http.MethodGet, "/api/v1/jobs", nil)
	badReq.AddCookie(&tampered)
	if _, ok := mgr.AuthenticateRequest(badReq); ok {
		t.Fatalf("expected tampered cookie to fail")
	}

	// Bearer & X-API-Key
	bearerReq := httptest.NewRequest(http.MethodGet, "/api/v1/jobs", nil)
	bearerReq.Header.Set("Authorization", "Bearer test-api-token-123")
	if p, ok := mgr.AuthenticateRequest(bearerReq); !ok || p.Method != "token" {
		t.Fatalf("expected bearer token auth, got ok=%v p=%+v", ok, p)
	}

	apiKeyReq := httptest.NewRequest(http.MethodGet, "/api/v1/jobs", nil)
	apiKeyReq.Header.Set("X-API-Key", "test-api-token-123")
	if p, ok := mgr.AuthenticateRequest(apiKeyReq); !ok || p.Method != "token" {
		t.Fatalf("expected X-API-Key auth, got ok=%v p=%+v", ok, p)
	}
}

func TestTokenExpiryAndDisableAuth(t *testing.T) {
	st := openAuthTestStore(t)
	mgr, err := NewManager(Config{
		Store:       st,
		SessionTTL:  time.Minute,
		DisableAuth: false,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	now := time.Unix(1700000000, 0).UTC()
	tok, err := mgr.SignToken(model.User{ID: "usr_1", Email: "u@example.com", Role: "admin"}, now)
	if err != nil {
		t.Fatalf("SignToken: %v", err)
	}
	if _, ok := mgr.VerifyToken(tok, now.Add(30*time.Second)); !ok {
		t.Fatalf("expected valid token before expiry")
	}
	if _, ok := mgr.VerifyToken(tok, now.Add(2*time.Minute)); ok {
		t.Fatalf("expected expired token to fail")
	}

	devMgr, err := NewManager(Config{Store: st, DisableAuth: true})
	if err != nil {
		t.Fatalf("NewManager DisableAuth: %v", err)
	}
	p, ok := devMgr.AuthenticateRequest(httptest.NewRequest(http.MethodGet, "/api/v1/jobs", nil))
	if !ok || p.Method != "disabled" {
		t.Fatalf("expected DisableAuth bypass, got ok=%v p=%+v", ok, p)
	}
}
