package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/sub0xdai/gocal-tui/internal/config"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"google.golang.org/api/calendar/v3"
)

var (
	defaultClientID     string
	defaultClientSecret string

	ErrCredentialsMissing = errors.New("auth: credentials file missing")
	ErrTokenMissing       = errors.New("auth: token file missing")
	ErrInvalidState       = errors.New("auth: invalid oauth state")
	ErrAuthFailed         = errors.New("auth: authorization failed")
)

type LoginOptions struct {
	Email       string
	NoBrowser   bool
	OpenBrowser func(string) error
}

type callbackResult struct {
	code string
	err  error
}

type persistingTokenSource struct {
	mu   sync.Mutex
	base oauth2.TokenSource
	path string
	last *oauth2.Token
}

func InstallCredentials(srcPath string, paths config.Paths) error {
	raw, err := os.ReadFile(srcPath)
	if err != nil {
		return fmt.Errorf("read credentials %s: %w", srcPath, err)
	}
	if _, err := google.ConfigFromJSON(raw, calendar.CalendarScope); err != nil {
		return fmt.Errorf("invalid Google OAuth credentials: %w", err)
	}
	return writeFileAtomic(paths.CredentialsPath, raw)
}

func Login(ctx context.Context, paths config.Paths, opts LoginOptions) error {
	cfg, err := loadConfig(paths.CredentialsPath)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("listen loopback: %w", err)
	}
	defer ln.Close()

	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		return fmt.Errorf("%w: unexpected listener address", ErrAuthFailed)
	}
	cfg.RedirectURL = fmt.Sprintf("http://127.0.0.1:%d/callback", addr.Port)

	state, err := generateState()
	if err != nil {
		return fmt.Errorf("generate state: %w", err)
	}
	verifier := oauth2.GenerateVerifier()

	ch := make(chan callbackResult, 1)
	srv := &http.Server{
		Handler:           newCallbackHandler(state, ch),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go serveLoopback(srv, ln, ch)

	authURL := buildAuthURL(cfg, state, verifier, opts.Email)
	launchAuthURL(authURL, opts)

	res, err := waitForCallback(ctx, ch)
	shutdownServer(srv)
	if err != nil {
		return err
	}
	if res.err != nil {
		return res.err
	}

	tok, err := cfg.Exchange(ctx, res.code, oauth2.VerifierOption(verifier))
	if err != nil {
		return fmt.Errorf("%w: %w", ErrAuthFailed, err)
	}
	if err := saveToken(paths.TokenPath, tok); err != nil {
		return err
	}
	_, _ = fmt.Fprintln(os.Stdout, "Signed in to Google Calendar.")
	return nil
}

func buildAuthURL(cfg *oauth2.Config, state, verifier, email string) string {
	urlOpts := []oauth2.AuthCodeOption{
		oauth2.AccessTypeOffline,
		oauth2.S256ChallengeOption(verifier),
		oauth2.SetAuthURLParam("prompt", "select_account consent"),
	}
	if hint := strings.TrimSpace(email); hint != "" {
		urlOpts = append(urlOpts, oauth2.SetAuthURLParam("login_hint", hint))
	}
	return cfg.AuthCodeURL(state, urlOpts...)
}

func launchAuthURL(authURL string, opts LoginOptions) {
	if !opts.NoBrowser {
		opener := opts.OpenBrowser
		if opener == nil {
			opener = openSystemBrowser
		}
		if err := opener(authURL); err == nil {
			fmt.Fprintf(
				os.Stdout,
				"Opening Google sign-in in your browser...\nIf it does not open, visit:\n\n%s\n\n",
				authURL,
			)
			return
		}
	}
	fmt.Fprintf(
		os.Stdout,
		"Open the following URL in your browser to sign in:\n\n%s\n\n",
		authURL,
	)
}

func openSystemBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	return cmd.Start()
}

func HTTPClient(ctx context.Context, paths config.Paths) (*http.Client, error) {
	cfg, err := loadConfig(paths.CredentialsPath)
	if err != nil {
		return nil, err
	}
	tok, err := loadToken(paths.TokenPath)
	if err != nil {
		return nil, err
	}
	cp := *tok
	src := &persistingTokenSource{
		base: cfg.TokenSource(ctx, tok),
		path: paths.TokenPath,
		last: &cp,
	}
	return oauth2.NewClient(ctx, src), nil
}

func (p *persistingTokenSource) Token() (*oauth2.Token, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	tok, err := p.base.Token()
	if err != nil {
		return nil, err
	}
	if tokenChanged(p.last, tok) {
		if err := saveToken(p.path, tok); err != nil {
			return nil, err
		}
		cp := *tok
		p.last = &cp
	}
	return tok, nil
}

func tokenChanged(prev, next *oauth2.Token) bool {
	if prev == nil {
		return true
	}
	return prev.AccessToken != next.AccessToken ||
		prev.RefreshToken != next.RefreshToken ||
		!prev.Expiry.Equal(next.Expiry)
}

func loadConfig(path string) (*oauth2.Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if cfg, ok := embeddedConfig(); ok {
				return cfg, nil
			}
			return nil, fmt.Errorf("%w: %s", ErrCredentialsMissing, path)
		}
		return nil, fmt.Errorf("read credentials: %w", err)
	}
	cfg, err := google.ConfigFromJSON(raw, calendar.CalendarScope)
	if err != nil {
		return nil, fmt.Errorf("parse credentials: %w", err)
	}
	return cfg, nil
}

func embeddedConfig() (*oauth2.Config, bool) {
	id := strings.TrimSpace(defaultClientID)
	if id == "" {
		return nil, false
	}
	return &oauth2.Config{
		ClientID:     id,
		ClientSecret: strings.TrimSpace(defaultClientSecret),
		Endpoint:     google.Endpoint,
		Scopes:       []string{calendar.CalendarScope},
	}, true
}

func loadToken(path string) (*oauth2.Token, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", ErrTokenMissing, path)
		}
		return nil, fmt.Errorf("read token: %w", err)
	}
	var tok oauth2.Token
	if err := json.Unmarshal(raw, &tok); err != nil {
		return nil, fmt.Errorf("parse token: %w", err)
	}
	return &tok, nil
}

func saveToken(path string, tok *oauth2.Token) error {
	if tok == nil {
		return fmt.Errorf("%w: nil token", ErrAuthFailed)
	}
	raw, err := json.MarshalIndent(tok, "", "  ")
	if err != nil {
		return fmt.Errorf("encode token: %w", err)
	}
	return writeFileAtomic(path, raw)
}

func writeFileAtomic(path string, raw []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".gocal-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpName := tmp.Name()
	if err := writeTempFile(tmp, raw); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("rename file: %w", err)
	}
	return nil
}

func writeTempFile(f *os.File, data []byte) error {
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return fmt.Errorf("chmod token: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return fmt.Errorf("write token: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("sync token: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close token: %w", err)
	}
	return nil
}

func generateState() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func newCallbackHandler(expectedState string, ch chan<- callbackResult) http.Handler {
	var once sync.Once
	send := func(res callbackResult) {
		once.Do(func() {
			ch <- res
		})
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if errParam := q.Get("error"); errParam != "" {
			send(callbackResult{err: fmt.Errorf("%w: %s", ErrAuthFailed, errParam)})
			http.Error(w, "Authorization failed. You may close this window.", http.StatusBadRequest)
			return
		}
		state := q.Get("state")
		if subtle.ConstantTimeCompare([]byte(state), []byte(expectedState)) != 1 {
			send(callbackResult{err: ErrInvalidState})
			http.Error(w, "Invalid state parameter.", http.StatusBadRequest)
			return
		}
		code := q.Get("code")
		if code == "" {
			send(callbackResult{err: fmt.Errorf("%w: missing code", ErrAuthFailed)})
			http.Error(w, "Missing authorization code.", http.StatusBadRequest)
			return
		}
		send(callbackResult{code: code})
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(
			w,
			"<!doctype html><html><body><h2>gocal-tui</h2>"+
				"<p>Signed in. You may close this tab and return to your terminal.</p>"+
				"</body></html>",
		)
	})
	return mux
}

func serveLoopback(srv *http.Server, ln net.Listener, ch chan<- callbackResult) {
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		select {
		case ch <- callbackResult{err: fmt.Errorf("loopback server: %w", err)}:
		default:
		}
	}
}

func waitForCallback(ctx context.Context, ch <-chan callbackResult) (callbackResult, error) {
	select {
	case <-ctx.Done():
		return callbackResult{}, ctx.Err()
	case res := <-ch:
		return res, nil
	}
}

func shutdownServer(srv *http.Server) {
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}
