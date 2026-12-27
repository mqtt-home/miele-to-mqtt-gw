package login

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mqtt-home/miele-to-mqtt-gw/config"
	"github.com/mqtt-home/miele-to-mqtt-gw/miele/api"
)

// provider is a stub of the current OAuth provider and of the device API.
type provider struct {
	forms      []url.Values
	token      func(form url.Values) (int, string)
	devicesOK  func(bearer string) bool
	legacyCode int
}

func (p *provider) start(t *testing.T) (*Client, *api.Client) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/realm/token", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(body))
		p.forms = append(p.forms, form)
		status, answer := p.token(form)
		w.WriteHeader(status)
		w.Write([]byte(answer))
	})
	mux.HandleFunc("/v1/devices/", func(w http.ResponseWriter, r *http.Request) {
		if p.devicesOK != nil && p.devicesOK(r.Header.Get("Authorization")) {
			w.Write([]byte(`{}`))
			return
		}
		http.Error(w, "no", http.StatusUnauthorized)
	})
	// the legacy provider refuses everything, as Miele does since 2026-12
	mux.HandleFunc("/thirdparty/token", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "invalid_client", http.StatusUnauthorized)
	})
	mux.HandleFunc("/oauth/auth", func(w http.ResponseWriter, _ *http.Request) {
		p.legacyCode++
		http.Error(w, "MIELE_API_MANAGEMENT_CALL_NOT_SUCCESSFUL", http.StatusUnauthorized)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	lc := NewClient()
	lc.BaseURL = srv.URL
	lc.OAuthAuthURL = srv.URL + "/realm/auth"
	lc.OAuthTokenURL = srv.URL + "/realm/token"
	return lc, &api.Client{HTTP: srv.Client(), BaseURL: srv.URL}
}

func loadConfig(t *testing.T, miele string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	content := `{"mqtt": {"url": "tcp://x", "topic": "miele"}, "miele": ` + miele + `}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := config.LoadConfig(path); err != nil {
		t.Fatal(err)
	}
	return dir
}

var at = time.Date(2026, 12, 18, 8, 0, 0, 0, time.UTC)

func TestAuthorizeURL(t *testing.T) {
	lc := NewClient()
	got, err := url.Parse(lc.AuthorizeURL(config.MieleConfig{ClientID: "cid"}, "https://miele.example/oauth/callback", "s1", "ch1"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Host != "auth.domestic.miele-iot.com" || got.Path != "/partner/realms/mcs/protocol/openid-connect/auth" {
		t.Errorf("endpoint: %s", got)
	}
	q := got.Query()
	want := map[string]string{
		"client_id": "cid", "response_type": "code", "scope": "openid mcs_thirdparty_read",
		"redirect_uri": "https://miele.example/oauth/callback", "state": "s1",
		"code_challenge": "ch1", "code_challenge_method": "S256",
	}
	for k, v := range want {
		if q.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, q.Get(k), v)
		}
	}
}

func TestCompleteLoginExchangesTheCodeAndWritesTheTokenFile(t *testing.T) {
	p := &provider{token: func(url.Values) (int, string) {
		return 200, `{"access_token":"a1","refresh_token":"r1","token_type":"Bearer","expires_in":3600,"refresh_expires_in":86400}`
	}}
	lc, apiC := p.start(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "token.json")
	loadConfig(t, `{"client-id": "cid", "client-secret": "csec", "persistToken": false, "token-file": "`+file+`"}`)

	m := NewManager()
	m.SetClients(lc, apiC)
	m.SetNowFunc(func() time.Time { return at })
	m.setRequired(true)

	if err := m.CompleteLogin(context.Background(), "the-code", "https://miele.example/oauth/callback", "ver"); err != nil {
		t.Fatal(err)
	}

	form := p.forms[0]
	for k, v := range map[string]string{
		"grant_type": "authorization_code", "code": "the-code", "client_id": "cid", "client_secret": "csec",
		"redirect_uri": "https://miele.example/oauth/callback", "code_verifier": "ver",
	} {
		if form.Get(k) != v {
			t.Errorf("%s = %q, want %q", k, form.Get(k), v)
		}
	}
	if m.CurrentAccessToken() != "a1" || m.LoginRequired() {
		t.Errorf("token %q, required %v", m.CurrentAccessToken(), m.LoginRequired())
	}

	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("token file mode %v, want 0600", info.Mode().Perm())
	}

	// A restart finds the token again.
	restarted := NewManager()
	restarted.RecoverFromConfig(config.Get())
	got := restarted.Current()
	if got == nil || got.AccessToken != "a1" || got.RefreshToken != "r1" || !got.ExpiresAt.Equal(at.Add(time.Hour)) || got.Lifetime != time.Hour || !got.RefreshExpiresAt.Equal(at.Add(24*time.Hour)) {
		t.Errorf("recovered: %+v", got)
	}
}

func TestLoginRefreshesAtTheCurrentProviderAndKeepsTheRotatedToken(t *testing.T) {
	p := &provider{
		token: func(form url.Values) (int, string) {
			if form.Get("grant_type") != "refresh_token" || form.Get("refresh_token") != "r1" {
				return 400, `{"error":"invalid_grant"}`
			}
			return 200, `{"access_token":"a2","refresh_token":"r2","token_type":"Bearer","expires_in":3600}`
		},
		devicesOK: func(bearer string) bool { return bearer == "Bearer a1" },
	}
	lc, apiC := p.start(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "token.json")
	loadConfig(t, `{"client-id": "cid", "client-secret": "csec", "persistToken": false, "token-file": "`+file+`"}`)

	m := NewManager()
	m.SetClients(lc, apiC)
	m.SetNowFunc(func() time.Time { return at })
	// five minutes left of an hour: due
	m.SetToken(&Token{AccessToken: "a1", RefreshToken: "r1", ExpiresAt: at.Add(5 * time.Minute), Lifetime: time.Hour})

	tok, err := m.Login(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if tok.AccessToken != "a2" || tok.RefreshToken != "r2" {
		t.Errorf("token: %+v", tok)
	}
	stored, _ := loadTokenFile(file)
	if stored == nil || stored.RefreshToken != "r2" {
		t.Errorf("token file must hold the rotated refresh token: %+v", stored)
	}
	if p.legacyCode != 0 {
		t.Error("the password login must not be tried when the refresh works")
	}
}

func TestLoginWithoutTokenAndWithoutPasswordAsksForTheBrowser(t *testing.T) {
	p := &provider{token: func(url.Values) (int, string) { return 400, `{}` }}
	lc, apiC := p.start(t)
	loadConfig(t, `{"client-id": "cid", "client-secret": "csec", "persistToken": false}`)

	m := NewManager()
	m.SetClients(lc, apiC)
	_, err := m.Login(context.Background())
	if !errors.Is(err, ErrLoginRequired) || !m.LoginRequired() {
		t.Errorf("err = %v, required = %v", err, m.LoginRequired())
	}
	if p.legacyCode != 0 {
		t.Error("no password configured: nothing to send to the legacy login")
	}
}

// What Miele answers since 2026-12: the old password login is refused.
func TestRefusedPasswordLoginAsksForTheBrowser(t *testing.T) {
	p := &provider{token: func(url.Values) (int, string) { return 400, `{}` }}
	lc, apiC := p.start(t)
	loadConfig(t, `{"client-id": "cid", "client-secret": "csec", "username": "a@b.c", "password": "pw", "persistToken": false}`)

	m := NewManager()
	m.SetClients(lc, apiC)
	_, err := m.Login(context.Background())
	if !errors.Is(err, ErrLoginRequired) || !m.LoginRequired() {
		t.Errorf("err = %v, required = %v", err, m.LoginRequired())
	}
	if p.legacyCode != 1 {
		t.Errorf("password login tried %d times, want once", p.legacyCode)
	}
}

func TestNeedsRefreshForShortLivedTokens(t *testing.T) {
	hour := func(left time.Duration) *Token {
		return &Token{ExpiresAt: at.Add(left), Lifetime: time.Hour}
	}
	if NeedsRefresh(hour(50*time.Minute), at) {
		t.Error("a fresh one-hour token must not be renewed at once")
	}
	if NeedsRefresh(hour(11*time.Minute), at) {
		t.Error("11 minutes left: not yet")
	}
	if !NeedsRefresh(hour(10*time.Minute), at) {
		t.Error("10 minutes left: due")
	}
	if !NeedsRefresh(hour(-time.Minute), at) {
		t.Error("expired: due")
	}
	// lifetime unknown (recovered from the config): the old rule, a day ahead
	if !NeedsRefresh(&Token{ExpiresAt: at.Add(23 * time.Hour)}, at) {
		t.Error("unknown lifetime keeps the 24h rule")
	}
}

// Miele's login server answered 503 for a day (2026-12-19). The token was not
// refused, so the bridge keeps it, does not ask for a login, and is back as
// soon as Miele is.
func TestOutageOfTheLoginServerIsNotALoginRequest(t *testing.T) {
	down := true
	p := &provider{
		token: func(url.Values) (int, string) {
			if down {
				return 503, `<html>503 Service Temporarily Unavailable</html>`
			}
			return 200, `{"access_token":"a2","refresh_token":"r2","token_type":"Bearer","expires_in":3600}`
		},
	}
	lc, apiC := p.start(t)
	loadConfig(t, `{"client-id": "cid", "client-secret": "csec", "persistToken": false}`)

	m := NewManager()
	m.SetClients(lc, apiC)
	m.SetNowFunc(func() time.Time { return at })
	m.SetToken(&Token{AccessToken: "a1", RefreshToken: "r1", ExpiresAt: at.Add(5 * time.Minute), Lifetime: time.Hour})

	_, err := m.Login(context.Background())
	if !errors.Is(err, ErrUnavailable) || errors.Is(err, ErrLoginRequired) {
		t.Fatalf("err = %v", err)
	}
	if m.LoginRequired() || !m.Unavailable() {
		t.Errorf("required = %v, unavailable = %v", m.LoginRequired(), m.Unavailable())
	}
	if cur := m.Current(); cur == nil || cur.RefreshToken != "r1" {
		t.Errorf("the token must be kept: %+v", cur)
	}

	down = false
	if _, err := m.Login(context.Background()); err != nil {
		t.Fatal(err)
	}
	if m.Unavailable() || m.LoginRequired() || m.Current().RefreshToken != "r2" {
		t.Errorf("back: unavailable = %v, required = %v, token %+v", m.Unavailable(), m.LoginRequired(), m.Current())
	}
}

// A refused refresh token still asks for the browser.
func TestRefusedRefreshTokenAsksForTheBrowser(t *testing.T) {
	p := &provider{token: func(url.Values) (int, string) { return 400, `{"error":"invalid_grant"}` }}
	lc, apiC := p.start(t)
	loadConfig(t, `{"client-id": "cid", "client-secret": "csec", "persistToken": false}`)

	m := NewManager()
	m.SetClients(lc, apiC)
	m.SetNowFunc(func() time.Time { return at })
	m.SetToken(&Token{AccessToken: "a1", RefreshToken: "r1", ExpiresAt: at.Add(5 * time.Minute), Lifetime: time.Hour})

	_, err := m.Login(context.Background())
	if !errors.Is(err, ErrLoginRequired) || !m.LoginRequired() || m.Unavailable() {
		t.Errorf("err = %v, required = %v, unavailable = %v", err, m.LoginRequired(), m.Unavailable())
	}
}

func TestCodeExchangeDuringAnOutageSaysSo(t *testing.T) {
	p := &provider{token: func(url.Values) (int, string) { return 503, `` }}
	lc, apiC := p.start(t)
	loadConfig(t, `{"client-id": "cid", "client-secret": "csec", "persistToken": false}`)

	m := NewManager()
	m.SetClients(lc, apiC)
	if err := m.CompleteLogin(context.Background(), "code", "https://x/oauth/callback", "ver"); !errors.Is(err, ErrUnavailable) || !m.Unavailable() {
		t.Errorf("err = %v, unavailable = %v", err, m.Unavailable())
	}
}

// The expiry of the refresh token survives a restart via the config file, and
// a refresh that keeps the refresh token without repeating its expiry.
func TestLoginExpiryIsKept(t *testing.T) {
	p := &provider{token: func(form url.Values) (int, string) {
		if form.Get("grant_type") == "authorization_code" {
			return 200, `{"access_token":"a1","refresh_token":"r1","expires_in":3600,"refresh_expires_in":86400}`
		}
		return 200, `{"access_token":"a2","expires_in":3600}`
	}}
	lc, apiC := p.start(t)
	dir := loadConfig(t, `{"client-id": "cid", "client-secret": "csec"}`)

	m := NewManager()
	m.SetClients(lc, apiC)
	m.SetNowFunc(func() time.Time { return at })
	if err := m.CompleteLogin(context.Background(), "code", "https://x/oauth/callback", "ver"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Login(context.Background()); err != nil {
		t.Fatal(err)
	}

	cfg, err := config.LoadConfig(filepath.Join(dir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	restarted := NewManager()
	restarted.RecoverFromConfig(cfg)
	want := at.Add(24 * time.Hour)
	if restarted.CurrentAccessToken() != "a2" || !m.LoginExpiresAt().Equal(want) || !restarted.LoginExpiresAt().Equal(want) {
		t.Errorf("before restart %v, after %v (%+v)", m.LoginExpiresAt(), restarted.LoginExpiresAt(), restarted.Current())
	}
}

// A browser login that finishes while a refresh of the old token is running
// wins, whatever the refresh brings.
func TestBrowserLoginWinsOverARunningRefresh(t *testing.T) {
	for name, refreshStatus := range map[string]int{"refresh succeeds": 200, "refresh refused": 400} {
		t.Run(name, func(t *testing.T) {
			refreshing, release := make(chan struct{}), make(chan struct{})
			exchanged := make(chan struct{})
			mux := http.NewServeMux()
			mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
				if r.FormValue("grant_type") == "authorization_code" {
					w.Write([]byte(`{"access_token":"new","refresh_token":"rnew","expires_in":3600}`))
					close(exchanged)
					return
				}
				close(refreshing)
				<-release
				w.WriteHeader(refreshStatus)
				w.Write([]byte(`{"access_token":"old2","refresh_token":"rold2","expires_in":3600}`))
			})
			srv := httptest.NewServer(mux)
			t.Cleanup(srv.Close)
			lc := NewClient()
			lc.BaseURL, lc.OAuthTokenURL = srv.URL, srv.URL+"/token"
			loadConfig(t, `{"client-id": "cid", "client-secret": "csec", "persistToken": false}`)

			m := NewManager()
			m.SetClients(lc, &api.Client{HTTP: srv.Client(), BaseURL: srv.URL})
			m.SetToken(&Token{AccessToken: "old", RefreshToken: "rold"})

			refreshDone, loginDone := make(chan struct{}), make(chan error, 1)
			go func() { defer close(refreshDone); m.Login(context.Background()) }()
			<-refreshing
			go func() { loginDone <- m.CompleteLogin(context.Background(), "code", "https://x/oauth/callback", "ver") }()
			<-exchanged
			// Without the lock the browser login would be done by now.
			time.Sleep(50 * time.Millisecond)
			close(release)
			<-refreshDone
			if err := <-loginDone; err != nil {
				t.Fatal(err)
			}
			if m.CurrentAccessToken() != "new" || m.LoginRequired() {
				t.Errorf("token %q, required %v", m.CurrentAccessToken(), m.LoginRequired())
			}
		})
	}
}

// A browser login that finishes while the old token is still being checked:
// the new token is neither refreshed nor replaced.
func TestBrowserLoginDuringTheConnectionCheck(t *testing.T) {
	var m *Manager
	p := &provider{token: func(form url.Values) (int, string) {
		if form.Get("grant_type") == "refresh_token" {
			t.Error("nothing to refresh")
		}
		return 200, `{"access_token":"new","refresh_token":"rnew","expires_in":3600}`
	}}
	p.devicesOK = func(string) bool {
		if err := m.CompleteLogin(context.Background(), "code", "https://x/oauth/callback", "ver"); err != nil {
			t.Error(err)
		}
		return false
	}
	lc, apiC := p.start(t)
	loadConfig(t, `{"client-id": "cid", "client-secret": "csec", "persistToken": false}`)
	m = NewManager()
	m.SetClients(lc, apiC)
	m.SetToken(&Token{AccessToken: "old", RefreshToken: "rold"})

	tok, err := m.Login(context.Background())
	if err != nil || tok.AccessToken != "new" || m.LoginRequired() {
		t.Errorf("token %+v, err %v", tok, err)
	}
}
