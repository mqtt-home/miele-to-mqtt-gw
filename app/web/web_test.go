package web

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mqtt-home/miele-to-mqtt-gw/config"
	"github.com/mqtt-home/miele-to-mqtt-gw/miele/transform"
)

const washer = `{
  "ident": {
    "deviceName": "",
    "type": {"value_localized": "Washing machine", "value_raw": 1},
    "deviceIdentLabel": {"techType": "WWR860"}
  },
  "state": {
    "ProgramID": {"value_localized": "Minimum iron", "value_raw": 3},
    "status": {"value_localized": "In use", "value_raw": 5},
    "programPhase": {"value_localized": "Rinsing", "value_raw": 261},
    "elapsedTime": [1, 34],
    "remainingTime": [0, 25],
    "targetTemperature": [{"value_raw": 4000}, {"value_raw": -32768}],
    "spinningSpeed": {"value_raw": 1200},
    "ecoFeedback": {"currentEnergyConsumption": {"value": 0.7}, "currentWaterConsumption": {"value": 30.0}},
    "signalFailure": false, "signalInfo": true, "signalDoor": false
  }
}`

func server(t *testing.T, dist string) *Server {
	t.Helper()
	cfg := config.Config{Names: map[string]string{"000187182559": "Waschmaschine"}}
	cfg.MQTT.Topic = "home/miele"
	cfg.Miele.Mode = "sse"
	cfg.Web = &config.WebConfig{Enabled: true, Dir: dist}
	s := New(cfg, nil)
	s.now = func() time.Time { return time.Date(2026, 12, 17, 18, 0, 0, 0, time.UTC) }
	return s
}

func running() transform.SmallMessage {
	return transform.SmallMessage{Phase: "UNKNOWN", PhaseID: 261, State: "RUNNING", RemainingDurationMinutes: 25, RemainingDuration: "0:25", TimeCompleted: "19:53"}
}

func TestDeviceCombinesSmallMessageAndFullPayload(t *testing.T) {
	s := server(t, t.TempDir())
	s.UpdateDevice("000187182559", running(), []byte(washer))

	d := s.Status().Devices[0]
	if d.Name != "Waschmaschine" || d.Type != "Washing machine" || d.TypeID != 1 || d.TechType != "WWR860" {
		t.Errorf("identity: %+v", d)
	}
	if d.State != "RUNNING" || d.Program != "Minimum iron" || d.PhaseText != "Rinsing" || d.StatusText != "In use" {
		t.Errorf("state: %+v", d)
	}
	if d.RemainingMinutes != 25 || d.ElapsedMinutes != 94 || d.TimeCompleted != "19:53" {
		t.Errorf("times: %+v", d)
	}
	if d.TargetTemperature == nil || *d.TargetTemperature != 40 {
		t.Errorf("target temperature: %v", d.TargetTemperature)
	}
	if d.SpinningSpeed == nil || *d.SpinningSpeed != 1200 {
		t.Errorf("spinning speed: %v", d.SpinningSpeed)
	}
	if d.EnergyKWh == nil || *d.EnergyKWh != 0.7 || d.WaterLitres == nil || *d.WaterLitres != 30 {
		t.Errorf("eco feedback: %v %v", d.EnergyKWh, d.WaterLitres)
	}
	if !d.SignalInfo || d.SignalFailure || d.SignalDoor {
		t.Errorf("signals: %+v", d)
	}
	if d.UpdatedAt != "2026-12-17T18:00:00Z" {
		t.Errorf("updated_at: %q", d.UpdatedAt)
	}
}

// Miele sends -32768 (on some appliances -3276800) for "no value".
func TestMissingValuesStayEmpty(t *testing.T) {
	raw := `{"state": {"targetTemperature": [{"value_raw": -3276800}], "spinningSpeed": {"value_raw": 0}}}`
	d := buildDevice("x", "", transform.SmallMessage{State: "OFF"}, []byte(raw), time.Now())
	if d.TargetTemperature != nil || d.SpinningSpeed != nil || d.EnergyKWh != nil {
		t.Errorf("expected no values: %+v", d)
	}
}

func TestUnreadablePayloadStillGivesADevice(t *testing.T) {
	d := buildDevice("x", "", transform.SmallMessage{State: "RUNNING"}, []byte("not json"), time.Now())
	if d.ID != "x" || d.State != "RUNNING" {
		t.Errorf("device: %+v", d)
	}
}

// The page expects a list: one null blanks it.
func TestStatusWithoutDevicesIsAnEmptyList(t *testing.T) {
	s := server(t, t.TempDir())
	recorder := httptest.NewRecorder()
	s.mux.ServeHTTP(recorder, httptest.NewRequest("GET", "/api/status", nil))

	body := recorder.Body.String()
	if !strings.Contains(body, `"devices":[]`) {
		t.Errorf("devices must be [], got %s", body)
	}
	if !strings.Contains(body, `"cloud":"unknown"`) || !strings.Contains(body, `"topic":"home/miele"`) {
		t.Errorf("unexpected status: %s", body)
	}
}

func TestDevicesAreSortedByTypeThenID(t *testing.T) {
	s := server(t, t.TempDir())
	s.UpdateDevice("b", running(), []byte(`{"ident":{"type":{"value_raw":7}}}`))
	s.UpdateDevice("c", running(), []byte(`{"ident":{"type":{"value_raw":1}}}`))
	s.UpdateDevice("a", running(), []byte(`{"ident":{"type":{"value_raw":7}}}`))

	var ids []string
	for _, d := range s.Status().Devices {
		ids = append(ids, d.ID)
	}
	if strings.Join(ids, ",") != "c,a,b" {
		t.Errorf("order: %v", ids)
	}
}

func TestEventsSendTheStateFirstAndThenEveryChange(t *testing.T) {
	s := server(t, t.TempDir())
	s.SetCloud("connected")
	ts := httptest.NewServer(s.mux)
	defer ts.Close()

	response, err := http.Get(ts.URL + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)

	next := func() Status {
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			if data, ok := strings.CutPrefix(line, "data: "); ok {
				var status Status
				if err := json.Unmarshal([]byte(data), &status); err != nil {
					t.Fatal(err)
				}
				return status
			}
		}
	}

	if first := next(); first.Cloud != "connected" || len(first.Devices) != 0 {
		t.Errorf("initial state: %+v", first)
	}
	s.UpdateDevice("000187182559", running(), []byte(washer))
	if second := next(); len(second.Devices) != 1 || second.Devices[0].State != "RUNNING" {
		t.Errorf("update: %+v", second)
	}
}

func dist(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"index.html": "<html>index</html>", "assets/app-abc123.js": "js"}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestStaticFiles(t *testing.T) {
	s := server(t, dist(t))
	cases := []struct {
		path, cache, body string
		status            int
	}{
		{"/", "no-cache", "<html>index</html>", 200},
		{"/assets/app-abc123.js", "public, max-age=31536000, immutable", "js", 200},
		// client-side route
		{"/some/page", "no-cache", "<html>index</html>", 200},
		// an old asset hash must not be answered with index.html
		{"/assets/app-old.js", "", "", 404},
		{"/api/nope", "", "", 404},
	}
	for _, c := range cases {
		recorder := httptest.NewRecorder()
		s.mux.ServeHTTP(recorder, httptest.NewRequest("GET", c.path, nil))
		if recorder.Code != c.status {
			t.Errorf("%s: status %d, want %d", c.path, recorder.Code, c.status)
			continue
		}
		if c.status != 200 {
			continue
		}
		if got := recorder.Header().Get("Cache-Control"); got != c.cache {
			t.Errorf("%s: Cache-Control %q, want %q", c.path, got, c.cache)
		}
		if got := recorder.Body.String(); got != c.body {
			t.Errorf("%s: body %q, want %q", c.path, got, c.body)
		}
		if recorder.Header().Get("X-Frame-Options") != "" {
			t.Errorf("%s: must stay embeddable", c.path)
		}
	}
}

type fakeAuth struct {
	required    bool
	unavailable bool
	code        string
	redirectURI string
	fail        bool
	challenge   string
	verifier    string
	expiresAt   time.Time
}

func (f *fakeAuth) LoginRequired() bool { return f.required }
func (f *fakeAuth) Unavailable() bool   { return f.unavailable }

func (f *fakeAuth) LoginExpiresAt() time.Time { return f.expiresAt }

func (f *fakeAuth) AuthorizeURL(redirectURI, state, challenge string) string {
	f.challenge = challenge
	return "https://miele.example/auth?redirect_uri=" + url.QueryEscape(redirectURI) + "&state=" + state
}

func (f *fakeAuth) CompleteLogin(_ context.Context, code, redirectURI, verifier string) error {
	if f.unavailable {
		return errors.New("503")
	}
	if f.fail {
		return errors.New("refused")
	}
	f.code, f.redirectURI, f.verifier, f.required = code, redirectURI, verifier, false
	return nil
}

func authServer(t *testing.T, auth *fakeAuth) *Server {
	t.Helper()
	cfg := config.Config{Names: map[string]string{}}
	cfg.Web = &config.WebConfig{Enabled: true, Dir: t.TempDir()}
	return New(cfg, auth)
}

// startLogin follows /oauth/login and returns the state and redirect URI Miele would get.
func startLogin(t *testing.T, s *Server, headers map[string]string) (state, redirectURI string) {
	t.Helper()
	request := httptest.NewRequest("GET", "http://10.0.0.5:8080/oauth/login", nil)
	for k, v := range headers {
		request.Header.Set(k, v)
	}
	recorder := httptest.NewRecorder()
	s.mux.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusFound {
		t.Fatalf("login: status %d", recorder.Code)
	}
	target, err := url.Parse(recorder.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	return target.Query().Get("state"), target.Query().Get("redirect_uri")
}

func callback(s *Server, query string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	s.mux.ServeHTTP(recorder, httptest.NewRequest("GET", "/oauth/callback?"+query, nil))
	return recorder
}

func TestLoginRoundTrip(t *testing.T) {
	auth := &fakeAuth{required: true}
	s := authServer(t, auth)
	if !s.Status().LoginRequired {
		t.Fatal("status must say that a login is required")
	}

	// behind a reverse proxy the public address counts
	state, redirectURI := startLogin(t, s, map[string]string{"X-Forwarded-Proto": "https", "X-Forwarded-Host": "miele.example.org"})
	if redirectURI != "https://miele.example.org/oauth/callback" {
		t.Errorf("redirect_uri = %q", redirectURI)
	}

	recorder := callback(s, "code=abc&state="+state)
	if got := recorder.Header().Get("Location"); recorder.Code != http.StatusFound || got != "/?login=ok" {
		t.Errorf("callback: %d %q", recorder.Code, got)
	}
	if auth.code != "abc" || auth.redirectURI != redirectURI {
		t.Errorf("exchange got code %q, redirect %q", auth.code, auth.redirectURI)
	}
	// PKCE: the exchange presents the secret behind the challenge
	sum := sha256.Sum256([]byte(auth.verifier))
	if len(auth.verifier) < 43 || auth.challenge != base64.RawURLEncoding.EncodeToString(sum[:]) {
		t.Errorf("verifier %q does not match challenge %q", auth.verifier, auth.challenge)
	}
	if s.Status().LoginRequired {
		t.Error("logged in now")
	}

	// the same answer a second time is refused
	if got := callback(s, "code=abc&state="+state).Header().Get("Location"); got != "/?login=expired" {
		t.Errorf("replay: %q", got)
	}
}

func TestRedirectURIWithoutProxyIsTheAddressOfTheRequest(t *testing.T) {
	_, redirectURI := startLogin(t, authServer(t, &fakeAuth{}), nil)
	if redirectURI != "http://10.0.0.5:8080/oauth/callback" {
		t.Errorf("redirect_uri = %q", redirectURI)
	}
}

func TestCallbackNobodyAskedForIsRefused(t *testing.T) {
	auth := &fakeAuth{required: true}
	s := authServer(t, auth)
	if got := callback(s, "code=abc&state=made-up").Header().Get("Location"); got != "/?login=expired" {
		t.Errorf("location %q", got)
	}
	if auth.code != "" {
		t.Error("the code must not be exchanged")
	}
}

func TestCallbackWithErrorOrRefusedCode(t *testing.T) {
	auth := &fakeAuth{required: true, fail: true}
	s := authServer(t, auth)

	state, _ := startLogin(t, s, nil)
	if got := callback(s, "error=access_denied&state="+state).Header().Get("Location"); got != "/?login=failed" {
		t.Errorf("denied: %q", got)
	}
	state, _ = startLogin(t, s, nil)
	if got := callback(s, "code=abc&state="+state).Header().Get("Location"); got != "/?login=failed" {
		t.Errorf("refused code: %q", got)
	}
}

func TestOutageAtMieleIsReportedInsteadOfALoginRequest(t *testing.T) {
	auth := &fakeAuth{unavailable: true}
	s := authServer(t, auth)
	if st := s.Status(); !st.MieleUnavailable || st.LoginRequired {
		t.Errorf("status: unavailable = %v, login required = %v", st.MieleUnavailable, st.LoginRequired)
	}
	state, _ := startLogin(t, s, nil)
	if got := callback(s, "code=abc&state="+state).Header().Get("Location"); got != "/?login=unavailable" {
		t.Errorf("callback: %q", got)
	}
}

func TestStatusWarnsBeforeTheLoginExpires(t *testing.T) {
	now := time.Date(2026, 12, 27, 8, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		expiresAt time.Time
		at        string
		soon      bool
	}{
		{time.Time{}, "", false},
		{now.AddDate(0, 0, 15), "2027-01-11T08:00:00Z", false},
		{now.AddDate(0, 0, 14), "2027-01-10T08:00:00Z", true},
	} {
		s := authServer(t, &fakeAuth{expiresAt: c.expiresAt})
		s.cfg.Miele.ReloginWarningDays = 14
		s.now = func() time.Time { return now }
		if st := s.Status(); st.LoginExpiresAt != c.at || st.LoginExpiresSoon != c.soon {
			t.Errorf("%v: at %q, soon %v", c.expiresAt, st.LoginExpiresAt, st.LoginExpiresSoon)
		}
	}
}
