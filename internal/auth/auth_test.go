package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sub0xdai/gocal-tui/internal/config"
	"golang.org/x/oauth2"
)

const testCredentialsJSON = `{
  "installed": {
    "client_id": "test-client-id.apps.googleusercontent.com",
    "project_id": "test-project",
    "auth_uri": "https://accounts.google.com/o/oauth2/auth",
    "token_uri": "https://oauth2.googleapis.com/token",
    "client_secret": "test-secret",
    "redirect_uris": ["http://localhost"]
  }
}`

type stubTokenSource struct {
	tok *oauth2.Token
	err error
}

func (s *stubTokenSource) Token() (*oauth2.Token, error) {
	return s.tok, s.err
}

func TestMissingCredentials(t *testing.T) {
	dir := t.TempDir()
	paths := config.Paths{
		ConfigDir:       dir,
		CredentialsPath: filepath.Join(dir, "credentials.json"),
		TokenPath:       filepath.Join(dir, "token.json"),
	}

	if err := Login(context.Background(), paths, LoginOptions{NoBrowser: true}); !errors.Is(
		err,
		ErrCredentialsMissing,
	) {
		t.Fatalf("Login() error = %v, want ErrCredentialsMissing", err)
	}
	if _, err := HTTPClient(context.Background(), paths); !errors.Is(err, ErrCredentialsMissing) {
		t.Fatalf("HTTPClient() error = %v, want ErrCredentialsMissing", err)
	}
}

func TestMissingToken(t *testing.T) {
	dir := t.TempDir()
	credPath := filepath.Join(dir, "credentials.json")
	if err := os.WriteFile(credPath, []byte(testCredentialsJSON), 0o600); err != nil {
		t.Fatalf("write credentials: %v", err)
	}
	paths := config.Paths{
		ConfigDir:       dir,
		CredentialsPath: credPath,
		TokenPath:       filepath.Join(dir, "token.json"),
	}

	if _, err := HTTPClient(context.Background(), paths); !errors.Is(err, ErrTokenMissing) {
		t.Fatalf("HTTPClient() error = %v, want ErrTokenMissing", err)
	}
}

func TestTokenSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	tokenPath := filepath.Join(dir, "nested", "token.json")
	expiry := time.Date(2027, 3, 15, 10, 30, 0, 0, time.UTC)
	want := &oauth2.Token{
		AccessToken:  "access-123",
		TokenType:    "Bearer",
		RefreshToken: "refresh-456",
		Expiry:       expiry,
	}

	if err := saveToken(tokenPath, want); err != nil {
		t.Fatalf("saveToken() error = %v", err)
	}

	info, err := os.Stat(tokenPath)
	if err != nil {
		t.Fatalf("stat token: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("token permissions = %o, want 0600", perm)
	}

	got, err := loadToken(tokenPath)
	if err != nil {
		t.Fatalf("loadToken() error = %v", err)
	}
	if got.AccessToken != want.AccessToken {
		t.Fatalf("AccessToken = %q, want %q", got.AccessToken, want.AccessToken)
	}
	if got.RefreshToken != want.RefreshToken {
		t.Fatalf("RefreshToken = %q, want %q", got.RefreshToken, want.RefreshToken)
	}
	if !got.Expiry.Equal(want.Expiry) {
		t.Fatalf("Expiry = %v, want %v", got.Expiry, want.Expiry)
	}
}

func TestPersistingTokenSourceSavesRefresh(t *testing.T) {
	dir := t.TempDir()
	tokenPath := filepath.Join(dir, "token.json")
	initial := &oauth2.Token{
		AccessToken:  "old-access",
		RefreshToken: "refresh-1",
		Expiry:       time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	if err := saveToken(tokenPath, initial); err != nil {
		t.Fatalf("save initial token: %v", err)
	}

	refreshed := &oauth2.Token{
		AccessToken:  "new-access",
		RefreshToken: "refresh-1",
		Expiry:       time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC),
	}
	cp := *initial
	src := &persistingTokenSource{
		base: &stubTokenSource{tok: refreshed},
		path: tokenPath,
		last: &cp,
	}

	got, err := src.Token()
	if err != nil {
		t.Fatalf("Token() error = %v", err)
	}
	if got.AccessToken != refreshed.AccessToken {
		t.Fatalf("AccessToken = %q, want %q", got.AccessToken, refreshed.AccessToken)
	}

	info, err := os.Stat(tokenPath)
	if err != nil {
		t.Fatalf("stat token: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("token permissions = %o, want 0600", perm)
	}

	persisted, err := loadToken(tokenPath)
	if err != nil {
		t.Fatalf("loadToken() error = %v", err)
	}
	if persisted.AccessToken != refreshed.AccessToken {
		t.Fatalf("persisted AccessToken = %q, want %q", persisted.AccessToken, refreshed.AccessToken)
	}
	if !persisted.Expiry.Equal(refreshed.Expiry) {
		t.Fatalf("persisted Expiry = %v, want %v", persisted.Expiry, refreshed.Expiry)
	}
}

func TestCallbackHandlerStateValidation(t *testing.T) {
	t.Run("rejects state mismatch", func(t *testing.T) {
		ch := make(chan callbackResult, 1)
		h := newCallbackHandler("expected-state", ch)

		req := httptest.NewRequest(http.MethodGet, "/callback?state=wrong&code=abc", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
		}
		res := <-ch
		if !errors.Is(res.err, ErrInvalidState) {
			t.Fatalf("err = %v, want ErrInvalidState", res.err)
		}
	})

	t.Run("rejects error query param", func(t *testing.T) {
		ch := make(chan callbackResult, 1)
		h := newCallbackHandler("expected-state", ch)

		req := httptest.NewRequest(http.MethodGet, "/callback?error=access_denied", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
		}
		res := <-ch
		if !errors.Is(res.err, ErrAuthFailed) {
			t.Fatalf("err = %v, want ErrAuthFailed", res.err)
		}
	})

	t.Run("accepts valid state and code", func(t *testing.T) {
		ch := make(chan callbackResult, 1)
		h := newCallbackHandler("expected-state", ch)

		req := httptest.NewRequest(
			http.MethodGet,
			"/callback?state=expected-state&code=auth-code-99",
			nil,
		)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		res := <-ch
		if res.err != nil {
			t.Fatalf("unexpected err = %v", res.err)
		}
		if res.code != "auth-code-99" {
			t.Fatalf("code = %q, want %q", res.code, "auth-code-99")
		}
	})
}

func TestBuildAuthURLWithPKCEAndEmail(t *testing.T) {
	dir := t.TempDir()
	credPath := filepath.Join(dir, "credentials.json")
	if err := os.WriteFile(credPath, []byte(testCredentialsJSON), 0o600); err != nil {
		t.Fatalf("write credentials: %v", err)
	}
	cfg, err := loadConfig(credPath)
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	cfg.RedirectURL = "http://127.0.0.1:12345/callback"

	verifier := oauth2.GenerateVerifier()
	rawURL := buildAuthURL(cfg, "state-xyz", verifier, "user@example.com")
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	q := u.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
		t.Fatalf("expected PKCE S256 challenge, got %v", q)
	}
	if q.Get("login_hint") != "user@example.com" {
		t.Fatalf("login_hint = %q, want user@example.com", q.Get("login_hint"))
	}
	if q.Get("prompt") != "select_account consent" {
		t.Fatalf("prompt = %q, want select_account consent", q.Get("prompt"))
	}
	if q.Get("access_type") != "offline" {
		t.Fatalf("access_type = %q, want offline", q.Get("access_type"))
	}

	noEmailURL := buildAuthURL(cfg, "state-xyz", verifier, "")
	u2, err := url.Parse(noEmailURL)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	if u2.Query().Get("login_hint") != "" {
		t.Fatalf("expected empty login_hint, got %q", u2.Query().Get("login_hint"))
	}
}

func TestInstallCredentials(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "download.json")
	if err := os.WriteFile(src, []byte(testCredentialsJSON), 0o644); err != nil {
		t.Fatalf("write src: %v", err)
	}
	dst := filepath.Join(dir, "cfg", "credentials.json")
	paths := config.Paths{CredentialsPath: dst}

	if err := InstallCredentials(src, paths); err != nil {
		t.Fatalf("InstallCredentials: %v", err)
	}
	info, err := os.Stat(dst)
	if err != nil {
		t.Fatalf("stat dst: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("permissions = %o, want 0600", perm)
	}

	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte(`{"not":"oauth"}`), 0o644); err != nil {
		t.Fatalf("write bad: %v", err)
	}
	badPaths := config.Paths{CredentialsPath: filepath.Join(dir, "bad-dst.json")}
	if err := InstallCredentials(bad, badPaths); err == nil {
		t.Fatal("expected error for invalid credentials JSON")
	}
}

func TestEmbeddedCredentialsFallbackAndOverride(t *testing.T) {
	origID, origSecret := defaultClientID, defaultClientSecret
	t.Cleanup(func() {
		defaultClientID = origID
		defaultClientSecret = origSecret
	})

	defaultClientID = "embedded-id.apps.googleusercontent.com"
	defaultClientSecret = "embedded-secret"

	dir := t.TempDir()
	missingPath := filepath.Join(dir, "missing.json")
	cfg, err := loadConfig(missingPath)
	if err != nil {
		t.Fatalf("loadConfig fallback: %v", err)
	}
	if cfg.ClientID != defaultClientID || cfg.ClientSecret != defaultClientSecret {
		t.Fatalf("got embedded (%q, %q)", cfg.ClientID, cfg.ClientSecret)
	}

	overridePath := filepath.Join(dir, "credentials.json")
	if err := os.WriteFile(overridePath, []byte(testCredentialsJSON), 0o600); err != nil {
		t.Fatalf("write override: %v", err)
	}
	cfg, err = loadConfig(overridePath)
	if err != nil {
		t.Fatalf("loadConfig override: %v", err)
	}
	if cfg.ClientID != "test-client-id.apps.googleusercontent.com" {
		t.Fatalf("expected credentials.json override, got %q", cfg.ClientID)
	}
}
