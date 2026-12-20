package web

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/philipparndt/go-logger"
)

// Auth is the login at Miele as the page needs it. Miele only offers a login
// with a browser: the page sends the browser to Miele, Miele sends it back to
// /oauth/callback with a code, and the bridge exchanges that for tokens.
type Auth interface {
	// LoginRequired reports whether the bridge has no working token.
	LoginRequired() bool
	// Unavailable reports whether the login server of Miele is down: the
	// bridge tries again on its own and a login would not help.
	Unavailable() bool
	// AuthorizeURL is the login page at Miele for this redirect URI and state.
	AuthorizeURL(redirectURI, state string) string
	// CompleteLogin exchanges the code for tokens and puts them to use.
	CompleteLogin(ctx context.Context, code, redirectURI string) error
}

// A login has to come back within this time.
const loginTTL = 15 * time.Minute

// pendingLogins remembers the logins that were started here, so a callback
// nobody asked for (CSRF) is refused.
type pendingLogins struct {
	mu     sync.Mutex
	states map[string]pendingLogin
}

type pendingLogin struct {
	redirectURI string
	started     time.Time
}

func (p *pendingLogins) add(redirectURI string, now time.Time) (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	state := hex.EncodeToString(raw)

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.states == nil {
		p.states = make(map[string]pendingLogin)
	}
	for s, login := range p.states {
		if now.Sub(login.started) > loginTTL {
			delete(p.states, s)
		}
	}
	p.states[state] = pendingLogin{redirectURI: redirectURI, started: now}
	return state, nil
}

// take returns the login for a state once.
func (p *pendingLogins) take(state string, now time.Time) (pendingLogin, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	login, ok := p.states[state]
	delete(p.states, state)
	if !ok || now.Sub(login.started) > loginTTL {
		return pendingLogin{}, false
	}
	return login, true
}

// redirectURI is where Miele sends the browser back: the configured one, or
// this server as the browser sees it (behind a reverse proxy the forwarded
// scheme and host).
func (s *Server) redirectURI(r *http.Request) string {
	if s.cfg.Miele.RedirectURI != "" {
		return s.cfg.Miele.RedirectURI
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if forwarded := r.Header.Get("X-Forwarded-Proto"); forwarded != "" {
		scheme = strings.TrimSpace(strings.Split(forwarded, ",")[0])
	}
	host := r.Host
	if forwarded := r.Header.Get("X-Forwarded-Host"); forwarded != "" {
		host = strings.TrimSpace(strings.Split(forwarded, ",")[0])
	}
	return scheme + "://" + host + "/oauth/callback"
}

func (s *Server) oauthLogin(w http.ResponseWriter, r *http.Request) {
	redirectURI := s.redirectURI(r)
	state, err := s.logins.add(redirectURI, s.now())
	if err != nil {
		http.Error(w, "could not start the login", http.StatusInternalServerError)
		return
	}
	logger.Info("Starting the login at Miele", "redirect_uri", redirectURI)
	http.Redirect(w, r, s.auth.AuthorizeURL(redirectURI, state), http.StatusFound)
}

func (s *Server) oauthCallback(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	login, ok := s.logins.take(query.Get("state"), s.now())
	if !ok {
		// Not started here, used twice, or too old.
		http.Redirect(w, r, "/?login=expired", http.StatusFound)
		return
	}
	if problem := query.Get("error"); problem != "" || query.Get("code") == "" {
		logger.Warn("Login at Miele was not completed", "error", problem, "description", query.Get("error_description"))
		http.Redirect(w, r, "/?login=failed", http.StatusFound)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	if err := s.auth.CompleteLogin(ctx, query.Get("code"), login.redirectURI); err != nil {
		if s.auth.Unavailable() {
			logger.Error("The login server of Miele is not available", "error", err)
			s.broadcast()
			http.Redirect(w, r, "/?login=unavailable", http.StatusFound)
			return
		}
		logger.Error("Miele refused the login code", "error", err)
		http.Redirect(w, r, "/?login=failed", http.StatusFound)
		return
	}
	s.broadcast()
	http.Redirect(w, r, "/?login=ok", http.StatusFound)
}
