package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mqtt-home/miele-to-mqtt-gw/config"
	"github.com/mqtt-home/miele-to-mqtt-gw/miele/transform"
	"github.com/mqtt-home/miele-to-mqtt-gw/version"
	"github.com/philipparndt/go-logger"
)

// Server holds the last known state of every appliance and serves the page.
type Server struct {
	cfg     config.Config
	distDir string
	mux     *http.ServeMux
	auth    Auth
	logins  pendingLogins

	mu      sync.RWMutex
	cloud   string
	updated time.Time
	devices map[string]Device

	clientsMu sync.RWMutex
	clients   map[chan string]struct{}

	now func() time.Time
}

// New builds the server; Start makes it listen. auth may be nil: then the
// page cannot start a login at Miele.
func New(cfg config.Config, auth Auth) *Server {
	distDir := "./web/dist/"
	if cfg.Web != nil && cfg.Web.Dir != "" {
		distDir = cfg.Web.Dir
	}
	s := &Server{
		cfg:     cfg,
		distDir: distDir,
		mux:     http.NewServeMux(),
		auth:    auth,
		cloud:   "unknown",
		devices: make(map[string]Device),
		clients: make(map[chan string]struct{}),
		now:     time.Now,
	}
	s.mux.HandleFunc("GET /api/health", s.health)
	s.mux.HandleFunc("GET /api/status", s.getStatus)
	s.mux.HandleFunc("GET /api/events", s.events)
	if auth != nil {
		s.mux.HandleFunc("GET /oauth/login", s.oauthLogin)
		s.mux.HandleFunc("GET /oauth/callback", s.oauthCallback)
	}
	// No X-Frame-Options / frame-ancestors: dashboards show the page in an
	// iframe.
	s.mux.HandleFunc("/", spaHandler(distDir))
	return s
}

// UpdateDevice records the newest state of one appliance and pushes it to
// the open pages.
func (s *Server) UpdateDevice(id string, small transform.SmallMessage, raw []byte) {
	now := s.now()
	device := buildDevice(id, s.cfg.Names[id], small, raw, now)

	s.mu.Lock()
	s.devices[id] = device
	s.updated = now
	s.mu.Unlock()

	s.broadcast()
}

// Refresh pushes the snapshot again, for changes the server does not see
// itself (the login state).
func (s *Server) Refresh() {
	s.broadcast()
}

// SetCloud records the state of the connection to the Miele cloud.
func (s *Server) SetCloud(state string) {
	s.mu.Lock()
	changed := s.cloud != state
	s.cloud = state
	s.mu.Unlock()

	if changed {
		s.broadcast()
	}
}

// Status is the current snapshot. Devices is never nil: the page expects a
// list.
func (s *Server) Status() Status {
	s.mu.RLock()
	defer s.mu.RUnlock()

	devices := make([]Device, 0, len(s.devices))
	for _, d := range s.devices {
		devices = append(devices, d)
	}
	sortDevices(devices)

	status := Status{
		Version: version.Version,
		Cloud:   s.cloud,
		Mode:    s.cfg.Miele.Mode,
		Topic:   s.cfg.MQTT.Topic,
		Devices: devices,
	}
	if s.auth != nil {
		status.LoginRequired = s.auth.LoginRequired()
		status.MieleUnavailable = s.auth.Unavailable()
		if at := s.auth.LoginExpiresAt(); !at.IsZero() {
			status.LoginExpiresAt = at.UTC().Format(time.RFC3339)
			status.LoginExpiresSoon = s.cfg.Miele.LoginExpiresSoon(at, s.now())
		}
	}
	if !s.updated.IsZero() {
		status.UpdatedAt = s.updated.UTC().Format(time.RFC3339)
	}
	return status
}

func (s *Server) getStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, s.Status())
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	status := s.Status()
	writeJSON(w, map[string]any{
		"status":    "ok",
		"cloud":     status.Cloud,
		"devices":   len(status.Devices),
		"timestamp": s.now().UTC().Format(time.RFC3339),
	})
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	_ = json.NewEncoder(w).Encode(value)
}

// broadcast pushes the snapshot to every open page. Sends do not block: a
// slow page drops a frame instead of stalling the bridge.
func (s *Server) broadcast() {
	s.clientsMu.RLock()
	defer s.clientsMu.RUnlock()
	if len(s.clients) == 0 {
		return
	}
	message, err := json.Marshal(s.Status())
	if err != nil {
		return
	}
	for client := range s.clients {
		select {
		case client <- string(message):
		default:
		}
	}
}

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	channel := make(chan string, 10)
	s.clientsMu.Lock()
	s.clients[channel] = struct{}{}
	s.clientsMu.Unlock()
	defer func() {
		s.clientsMu.Lock()
		delete(s.clients, channel)
		s.clientsMu.Unlock()
	}()

	// The state right away, so the page is correct on first paint.
	if initial, err := json.Marshal(s.Status()); err == nil {
		fmt.Fprintf(w, "data: %s\n\n", initial)
	}
	flusher, canFlush := w.(http.Flusher)
	if canFlush {
		flusher.Flush()
	}

	// Proxies cut a stream that stays silent; appliances that are off report
	// nothing for hours.
	keepAlive := time.NewTicker(25 * time.Second)
	defer keepAlive.Stop()

	for {
		select {
		case message := <-channel:
			if _, err := fmt.Fprintf(w, "data: %s\n\n", message); err != nil {
				return
			}
		case <-keepAlive.C:
			if _, err := fmt.Fprint(w, ": keep-alive\n\n"); err != nil {
				return
			}
		case <-r.Context().Done():
			return
		}
		if canFlush {
			flusher.Flush()
		}
	}
}

// spaHandler serves the built UI. Hashed assets are cached forever;
// index.html must be revalidated, otherwise a browser keeps an old index.html
// after an update and asks for asset hashes that no longer exist. A missing
// asset is a 404: answering it with index.html (200, text/html) makes the
// browser drop the stylesheet and render the page unstyled. See spa_test.go.
func spaHandler(distDir string) http.HandlerFunc {
	fileServer := http.FileServer(http.Dir(distDir))
	return func(w http.ResponseWriter, r *http.Request) {
		if f, err := http.Dir(distDir).Open(r.URL.Path); err == nil {
			st, _ := f.Stat()
			f.Close()
			if st != nil && !st.IsDir() {
				if strings.HasPrefix(r.URL.Path, "/assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "no-cache")
				}
				fileServer.ServeHTTP(w, r)
				return
			}
		}
		if strings.HasPrefix(r.URL.Path, "/assets/") || strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/oauth/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, filepath.Join(distDir, "index.html"))
	}
}

// Start listens in the background. A port that is taken or a missing page is
// logged and never stops the bridge: MQTT is what it is for.
func (s *Server) Start(port int) {
	if _, err := os.Stat(filepath.Join(s.distDir, "index.html")); err != nil {
		logger.Warn("Web UI files not found, only the API will answer", "dir", s.distDir)
	}
	addr := ":" + strconv.Itoa(port)
	logger.Info("Starting web server", "address", addr)
	go func() {
		if err := http.ListenAndServe(addr, s.mux); err != nil {
			logger.Error("Web server failed", "error", err)
		}
	}()
}
