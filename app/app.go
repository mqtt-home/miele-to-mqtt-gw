package main

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/mqtt-home/miele-to-mqtt-gw/bridge"
	"github.com/mqtt-home/miele-to-mqtt-gw/config"
	"github.com/mqtt-home/miele-to-mqtt-gw/metrics"
	"github.com/mqtt-home/miele-to-mqtt-gw/miele/api"
	"github.com/mqtt-home/miele-to-mqtt-gw/miele/login"
	"github.com/mqtt-home/miele-to-mqtt-gw/miele/sse"
	"github.com/mqtt-home/miele-to-mqtt-gw/miele/transform"
	"github.com/mqtt-home/miele-to-mqtt-gw/web"
	"github.com/philipparndt/go-logger"
	"github.com/philipparndt/mqtt-gateway/mqtt"
)

// app wires together login + SSE + polling + MQTT publishing. It is created
// once per run by main, after config has been loaded and MQTT has connected.
type app struct {
	cfg config.Config
	mgr *login.Manager
	api *api.Client
	pub *bridge.Publisher
	sse *sse.Client

	mu          sync.Mutex
	stopRefresh chan struct{}
	stopPolling chan struct{}
	refreshDone chan struct{}
	pollingDone chan struct{}

	// web is nil unless the web UI is enabled in the config.
	web *web.Server

	lastLoginAttempt time.Time
}

func newApp(cfg config.Config, mgr *login.Manager) *app {
	a := &app{
		cfg: cfg,
		mgr: mgr,
		api: api.NewClient(),
		pub: bridge.New(cfg),
	}
	if cfg.Web != nil && cfg.Web.Enabled {
		a.web = web.New(cfg, browserLogin{a})
	}
	return a
}

// browserLogin is the login at Miele as the web UI drives it.
type browserLogin struct{ a *app }

func (b browserLogin) LoginRequired() bool { return b.a.mgr.LoginRequired() }
func (b browserLogin) Unavailable() bool   { return b.a.mgr.Unavailable() }

func (b browserLogin) LoginExpiresAt() time.Time { return b.a.mgr.LoginExpiresAt() }

func (b browserLogin) AuthorizeURL(redirectURI, state, challenge string) string {
	return b.a.mgr.AuthorizeURL(redirectURI, state, challenge)
}

// CompleteLogin stores the new token and puts it to use at once: the SSE
// stream reconnects with it and the appliances are fetched.
func (b browserLogin) CompleteLogin(ctx context.Context, code, redirectURI, verifier string) error {
	if err := b.a.mgr.CompleteLogin(ctx, code, redirectURI, verifier); err != nil {
		return err
	}
	b.a.publishLoginExpiry()
	if b.a.sse != nil {
		b.a.sse.Close()
	}
	go b.a.pollOnce(context.Background())
	return nil
}

// setCloud reports the state of the Miele cloud connection to MQTT and, when
// it is enabled, to the web UI.
func (a *app) setCloud(state string) {
	a.pub.PublishMieleState(state)
	if a.web != nil {
		a.web.SetCloud(state)
	}
}

// start launches SSE (when configured), the polling loop, and the periodic
// token-refresh check. It does NOT block.
func (a *app) start(ctx context.Context) {
	if a.web != nil {
		a.web.Start(a.cfg.Web.Port)
	}

	metrics.SetSSEConnection("unknown")
	a.setCloud("unknown")
	a.mgr.SetOnRefresh(metrics.RecordTokenRefresh)
	a.publishLoginExpiry()

	if a.cfg.Miele.Mode == "sse" {
		backoff := a.cfg.Miele.SSEBackoff
		a.sse = sse.Start(sse.Options{
			AccessToken:      a.mgr.CurrentAccessToken,
			OnDevices:        a.onDevices,
			OnEvent:          metrics.RecordSSEEvent,
			OnPollingHealthy: pollingHealthy,
			OnFailure:        metrics.RecordSSEFailure,
			OnSuccess:        metrics.RecordSSESuccess,
			OnStatus: func(s string) {
				switch s {
				case "connected":
					metrics.SetSSEConnection("connected")
					a.setCloud("connected")
				case "disconnected":
					metrics.SetSSEConnection("disconnected")
					a.setCloud("disconnected")
				case "degraded":
					metrics.SetSSEConnection("degraded")
					a.setCloud("degraded")
				}
			},
			BaseReconnectDelay: backoff.BaseDelayDuration(),
			MaxReconnectDelay:  backoff.MaxDelayDuration(),
			FailureThreshold:   backoff.FailureThreshold,
		})
	} else {
		logger.Info("SSE disabled; running in polling-only mode")
	}

	a.startPolling(ctx)
	a.startRefreshCheck(ctx)
}

// onDevices is the single device-update path used by both SSE and polling.
func (a *app) onDevices(devs []api.Device) {
	now := time.Now()
	for _, d := range devs {
		small := transform.Build(d, now)
		metrics.RecordDevice(d.ID, small)
		a.pub.PublishDevice(d.ID, small, []byte(d.Data))
		if a.web != nil {
			a.web.UpdateDevice(d.ID, small, []byte(d.Data))
		}
	}
}

// startPolling runs the polling loop. In SSE mode it still runs as a fallback
// (per commit 7620b8e); the dedup layer suppresses redundant publishes.
func (a *app) startPolling(ctx context.Context) {
	interval := time.Duration(a.cfg.Miele.PollingInterval) * time.Second
	if interval <= 0 {
		interval = 60 * time.Second
	}
	a.stopPolling = make(chan struct{})
	a.pollingDone = make(chan struct{})

	logger.Info("Polling started", "interval", interval)

	// Run an initial fetch right away so retained MQTT state appears quickly.
	go func() {
		defer close(a.pollingDone)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		a.pollOnce(ctx)
		for {
			select {
			case <-a.stopPolling:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				a.pollOnce(ctx)
			}
		}
	}()
}

func (a *app) pollOnce(ctx context.Context) {
	tok := a.mgr.CurrentAccessToken()
	if tok == "" {
		logger.Warn("Polling skipped: no access token")
		return
	}
	logger.Debug("Polling devices")
	now := time.Now()
	metrics.RecordPollAttempt(now)
	devs, err := a.api.FetchDevices(ctx, tok)
	if err != nil {
		metrics.RecordPollError(time.Now(), err)
		logger.Error("Polling failed", "error", err)
		return
	}
	first := metrics.PollSuccessTotal() == 0
	metrics.RecordPollSuccess(time.Now())
	if first {
		ids := make([]string, 0, len(devs))
		for _, d := range devs {
			ids = append(ids, d.ID)
		}
		logger.Info("Polled devices", "devices", ids)
	}
	a.onDevices(devs)
}

// startRefreshCheck runs the once-per-minute token-refresh decision loop. On
// a positive decision it forces an SSE close (so the next reconnect uses the
// new bearer) and re-runs Login.
func (a *app) startRefreshCheck(ctx context.Context) {
	a.stopRefresh = make(chan struct{})
	a.refreshDone = make(chan struct{})

	go func() {
		defer close(a.refreshDone)
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-a.stopRefresh:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				a.maybeRefresh(ctx)
				a.publishLoginExpiry()
			}
		}
	}()
}

func (a *app) maybeRefresh(ctx context.Context) {
	// Waiting for the user's browser login: asking Miele again every minute
	// changes nothing and only risks locking the account.
	if a.mgr.LoginRequired() && time.Since(a.lastLoginAttempt) < loginRetryInterval {
		return
	}
	// Miele's login server is down: ask again every few minutes.
	if a.mgr.Unavailable() && time.Since(a.lastLoginAttempt) < unavailableRetryInterval {
		return
	}
	waiting := a.mgr.LoginRequired() || a.mgr.Unavailable()
	tok := a.mgr.Current()
	if tok != nil && !waiting && !login.NeedsRefresh(tok, time.Now()) {
		return
	}
	if tok == nil && !waiting {
		return
	}
	logger.Info("Token refresh required. Reconnecting.")
	a.lastLoginAttempt = time.Now()
	if _, err := a.mgr.Login(ctx); err != nil {
		logger.Error("Re-login failed", "error", err)
		if errors.Is(err, login.ErrLoginRequired) || errors.Is(err, login.ErrUnavailable) {
			a.setCloud("disconnected")
		}
		if a.web != nil {
			a.web.Refresh()
		}
		return
	}
	// The stream reconnects with the new bearer.
	if a.sse != nil {
		a.sse.Close()
	}
	if a.web != nil {
		a.web.Refresh()
	}
}

// publishLoginExpiry tells MQTT when the login at Miele expires and warns when
// the user has to act.
func (a *app) publishLoginExpiry() {
	expiresAt := a.mgr.LoginExpiresAt()
	a.pub.PublishNextLogin(expiresAt)
	a.pub.PublishWarning(loginWarning(a.cfg.Miele, a.mgr.LoginRequired(), expiresAt, time.Now()))
}

// loginWarning is the message for the user, or "" when there is nothing to do.
func loginWarning(cfg config.MieleConfig, required bool, expiresAt, now time.Time) string {
	if required {
		return "Login at Miele required: open the web UI and log in"
	}
	if cfg.LoginExpiresSoon(expiresAt, now) {
		return "Login at Miele expires on " + expiresAt.UTC().Format(time.DateOnly) + ": open the web UI and log in again"
	}
	return ""
}

// loginRetryInterval is how often the bridge tries on its own while it waits
// for a browser login.
const loginRetryInterval = 30 * time.Minute

// unavailableRetryInterval is how often the bridge asks again while the login
// server of Miele is down.
const unavailableRetryInterval = 5 * time.Minute

// pollingHealthy reports whether the polling loop has had at least one
// successful poll since process start. The SSE client uses this to decide
// whether a sustained failure streak should surface as `degraded` (polling
// is filling in) or stay on `disconnected` (nothing is working).
func pollingHealthy() bool {
	return metrics.PollSuccessTotal() > 0
}

// stop tears down all background loops.
func (a *app) stop() {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.sse != nil {
		a.sse.Stop()
	}
	if a.stopPolling != nil {
		close(a.stopPolling)
		<-a.pollingDone
		a.stopPolling = nil
	}
	if a.stopRefresh != nil {
		close(a.stopRefresh)
		<-a.refreshDone
		a.stopRefresh = nil
	}
	// Clear retained HA discovery topics before the final state publish so HA
	// removes the device from its registry on graceful shutdown.
	a.pub.CleanupDiscovery()
	// Publish a final disconnected state so subscribers see a clean transition.
	mqtt.PublishAbsolute(a.cfg.MieleStateTopic(), "disconnected", a.cfg.MQTT.Retain)
}
