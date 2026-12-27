package login

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/mqtt-home/miele-to-mqtt-gw/config"
	"github.com/mqtt-home/miele-to-mqtt-gw/miele/api"
	"github.com/philipparndt/go-logger"
)

// Manager owns the current token, performs login/refresh, and persists tokens
// back to the config file when enabled. It is safe for concurrent use.
type Manager struct {
	mu        sync.RWMutex
	tok       *Token
	login     *Client
	devices   *api.Client
	now       func() time.Time
	onRefresh func(now, expiresAt time.Time)
	// required is set while only a browser login can get a working token.
	required bool
	// unavailable is set while the login server of Miele is down: the token
	// could not be renewed, but nothing says that it is no longer good.
	unavailable bool

	// installMu is held from reading the token until its replacement is
	// stored. Without it a refresh that is still running could overwrite the
	// token of a browser login that finished in the meantime.
	installMu sync.Mutex
}

// ErrLoginRequired means the bridge cannot log in on its own: there is no
// usable token, and the password login of the legacy provider is not
// configured or was refused. The user has to log in with a browser.
var ErrLoginRequired = errors.New("browser login at Miele required")

// NewManager builds a Manager with default Miele API clients. Tests can
// substitute clients via the exported fields.
func NewManager() *Manager {
	return &Manager{
		login:   NewClient(),
		devices: api.NewClient(),
		now:     time.Now,
	}
}

// SetClients lets tests inject stubbed HTTP clients.
func (m *Manager) SetClients(login *Client, devices *api.Client) {
	m.login = login
	m.devices = devices
}

// SetNowFunc lets tests pin the clock.
func (m *Manager) SetNowFunc(now func() time.Time) {
	m.now = now
}

// SetOnRefresh registers a callback invoked after every successful Login
// (whether via refresh-token or full code+token). It is used by the metrics
// layer to record refresh events without introducing an import dependency.
func (m *Manager) SetOnRefresh(fn func(now, expiresAt time.Time)) {
	m.onRefresh = fn
}

// Current returns the in-memory token, or nil if none.
func (m *Manager) Current() *Token {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.tok == nil {
		return nil
	}
	t := *m.tok
	return &t
}

// CurrentAccessToken returns the current bearer string or "".
func (m *Manager) CurrentAccessToken() string {
	t := m.Current()
	if t == nil {
		return ""
	}
	return t.AccessToken
}

// SetToken installs a token without touching the network. Used to bootstrap
// from config.miele.token.
func (m *Manager) SetToken(t *Token) {
	m.mu.Lock()
	m.tok = t
	m.mu.Unlock()
}

// RecoverFromConfig installs a token from a config block when present. If
// validUntil is missing or unparseable, expiry defaults to now+1h to match
// lib/config/config.ts:recoverToken.
func (m *Manager) RecoverFromConfig(c config.Config) {
	if c.Miele.TokenFile != "" {
		t, err := loadTokenFile(c.Miele.TokenFile)
		if err != nil {
			logger.Error("Failed to read the token file", "file", c.Miele.TokenFile, "error", err)
		} else if t != nil {
			m.SetToken(t)
			logger.Info("Recovered token from the token file")
			return
		}
	}
	if c.Miele.Token == nil {
		return
	}
	tc := c.Miele.Token
	var validUntil time.Time
	if tc.ValidUntil != "" {
		if parsed, err := time.Parse(time.RFC3339, tc.ValidUntil); err == nil {
			validUntil = parsed
		}
	}
	if validUntil.IsZero() {
		validUntil = m.now().Add(time.Hour)
	}
	var refreshValidUntil time.Time
	if parsed, err := time.Parse(time.RFC3339, tc.RefreshValidUntil); err == nil {
		refreshValidUntil = parsed
	}
	m.SetToken(&Token{
		AccessToken:      tc.Access,
		RefreshToken:     tc.Refresh,
		TokenType:        "Bearer",
		ExpiresAt:        validUntil,
		RefreshExpiresAt: refreshValidUntil,
	})
	logger.Info("Recovered token from config")
}

// LoginRequired reports whether only a browser login can get the bridge
// going again.
func (m *Manager) LoginRequired() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.required
}

func (m *Manager) setRequired(required bool) {
	m.mu.Lock()
	m.required = required
	m.unavailable = false
	m.mu.Unlock()
}

// Unavailable reports whether the bridge is waiting for the login server of
// Miele to come back. It tries again on its own; a login would not help.
func (m *Manager) Unavailable() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.unavailable
}

func (m *Manager) setUnavailable() {
	m.mu.Lock()
	m.unavailable = true
	m.mu.Unlock()
}

// AuthorizeURL is where the browser has to go for the login at Miele.
func (m *Manager) AuthorizeURL(redirectURI, state, challenge string) string {
	return m.login.AuthorizeURL(config.Get().Miele, redirectURI, state, challenge)
}

// LoginExpiresAt is when the refresh token ends: from then on the bridge
// cannot renew its access and the user has to log in again. Zero when unknown.
func (m *Manager) LoginExpiresAt() time.Time {
	t := m.Current()
	if t == nil {
		return time.Time{}
	}
	return t.RefreshExpiresAt
}

// CompleteLogin finishes a browser login: it exchanges the code Miele sent
// back for tokens and stores them.
func (m *Manager) CompleteLogin(ctx context.Context, code, redirectURI, verifier string) error {
	res, err := m.login.ExchangeCode(ctx, config.Get().Miele, code, redirectURI, verifier)
	if err != nil {
		if errors.Is(err, ErrUnavailable) {
			m.setUnavailable()
		}
		return err
	}
	t := Convert(res, m.now())
	// Waits for a running refresh, then replaces its result. The code is
	// exchanged before: it is only valid for a short time.
	m.installMu.Lock()
	defer m.installMu.Unlock()
	m.SetToken(&t)
	m.finish(&t)
	logger.Info("Browser login successful")
	return nil
}

// Login obtains a fresh token without the user:
//
//  1. If we have a token, try fetching devices with it.
//  2. If that fails OR the token is about to expire, try the refresh-token
//     grant: first at the current provider, then at the legacy one (a token
//     only works where it was issued).
//  3. If that fails OR we never had a token, and username and password are
//     configured, perform the password login of the legacy provider. Miele has
//     switched it off for the countries of the current provider.
//
// When none of it works the error wraps ErrLoginRequired: the user has to log
// in with a browser (CompleteLogin).
//
// On success the token is stored in memory, in miele.token-file when set, and
// (when config.miele.persistToken is true) in the config file.
func (m *Manager) Login(ctx context.Context) (*Token, error) {
	cfg := config.Get().Miele
	now := m.now()

	checked := m.CurrentAccessToken()
	connected := m.assertConnection(ctx)

	m.installMu.Lock()
	defer m.installMu.Unlock()
	current := m.Current()
	if current != nil && current.AccessToken != checked {
		// Someone else got a new token meanwhile (a browser login): that one
		// is already stored, and the check above was about the old one.
		return current, nil
	}
	outage := false

	if current != nil && current.RefreshToken != "" && (!connected || NeedsRefresh(current, now)) {
		res, err := m.login.RefreshOAuthToken(ctx, cfg, current.RefreshToken)
		if err != nil {
			outage = errors.Is(err, ErrUnavailable)
			var legacyErr error
			res, legacyErr = m.login.RefreshToken(ctx, cfg, current.RefreshToken)
			if legacyErr != nil {
				err = fmt.Errorf("current provider: %v; legacy provider: %v", err, legacyErr)
			} else {
				err = nil
			}
		}
		if err != nil {
			logger.Error("Token refresh failed. Falling back to full login.", "error", err)
			connected = false
		} else {
			// A provider that does not rotate the refresh token may leave it out.
			if res.RefreshToken == "" {
				res.RefreshToken = current.RefreshToken
			}
			t := Convert(res, m.now())
			if t.RefreshExpiresAt.IsZero() && t.RefreshToken == current.RefreshToken {
				t.RefreshExpiresAt = current.RefreshExpiresAt
			}
			m.SetToken(&t)
			connected = true
		}
	}

	if !connected || m.Current() == nil {
		if cfg.Username == "" || cfg.Password == "" {
			if outage {
				// The token was not refused, Miele just did not answer:
				// keep it and try again later instead of asking for a login.
				m.setRequired(false)
				m.setUnavailable()
				return nil, ErrUnavailable
			}
			m.setRequired(true)
			return nil, ErrLoginRequired
		}
		code, err := m.login.FetchCode(ctx, cfg)
		if err != nil {
			m.setRequired(true)
			return nil, fmt.Errorf("%w (password login refused: %v)", ErrLoginRequired, err)
		}
		res, err := m.login.FetchToken(ctx, cfg, code)
		if err != nil {
			return nil, err
		}
		t := Convert(res, m.now())
		m.SetToken(&t)
	}

	final := m.Current()
	if final == nil {
		return nil, errors.New("login: token is nil after login flow")
	}

	m.finish(final)
	logger.Info("Login successful")
	return final, nil
}

// finish stores a token that works and tells the listeners.
func (m *Manager) finish(final *Token) {
	cfg := config.Get().Miele
	m.setRequired(false)

	if cfg.TokenFile != "" {
		if err := saveTokenFile(cfg.TokenFile, final); err != nil {
			logger.Error("Failed to write the token file", "file", cfg.TokenFile, "error", err)
		}
	}

	if cfg.PersistToken {
		tc := config.TokenConfig{
			Access:     final.AccessToken,
			Refresh:    final.RefreshToken,
			ValidUntil: final.ExpiresAt.UTC().Format(time.RFC3339),
		}
		if !final.RefreshExpiresAt.IsZero() {
			tc.RefreshValidUntil = final.RefreshExpiresAt.UTC().Format(time.RFC3339)
		}
		config.PersistToken(tc)
	}

	if m.onRefresh != nil {
		m.onRefresh(m.now(), final.ExpiresAt)
	}
}

// assertConnection mirrors lib/miele/login/login.ts:assertConnection: a
// successful FetchDevices call indicates we still have a working token.
func (m *Manager) assertConnection(ctx context.Context) bool {
	t := m.Current()
	if t == nil || t.AccessToken == "" {
		return false
	}
	if _, err := m.devices.FetchDevices(ctx, t.AccessToken); err != nil {
		logger.Debug("Connection assertion failed", "error", err)
		return false
	}
	return true
}
