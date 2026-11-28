package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeClock advances only when the flow sleeps.
type fakeClock struct {
	mu    sync.Mutex
	now   time.Time
	slept []time.Duration
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Sleep(ctx context.Context, d time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.slept = append(c.slept, d)
	c.now = c.now.Add(d)
	return ctx.Err()
}

type answer struct {
	status      int
	contentType string
	body        string
}

func oauthErr(code string) answer {
	return answer{http.StatusBadRequest, "application/json", `{"error":"` + code + `","error_description":"described"}`}
}

var granted = answer{http.StatusOK, "application/json", `{"access_token":"odp_pat_secret","token_type":"Bearer","expires_in":7776000,"scope":"addons:read"}`}

// fakeRegistry answers the device code request with code and every token
// request with the next of tokens, repeating the last one.
func fakeRegistry(t *testing.T, code answer, tokens ...answer) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	polls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
			t.Errorf("got %s with Content-Type %q", r.Method, r.Header.Get("Content-Type"))
		}
		if !strings.HasPrefix(r.Header.Get("User-Agent"), "odoopack/") {
			t.Errorf("got User-Agent %q", r.Header.Get("User-Agent"))
		}
		if err := r.ParseForm(); err != nil || r.PostForm.Get("client_id") != "odoopack-cli" {
			t.Errorf("got form %v, %v", r.PostForm, err)
		}
		var a answer
		switch r.URL.Path {
		case "/oauth/device/code":
			a = code
		case "/oauth/token":
			if r.PostForm.Get("grant_type") != "urn:ietf:params:oauth:grant-type:device_code" || r.PostForm.Get("device_code") != "device-secret" {
				t.Errorf("got token form %v", r.PostForm)
			}
			mu.Lock()
			a = tokens[min(polls, len(tokens)-1)]
			polls++
			mu.Unlock()
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", a.contentType)
		w.WriteHeader(a.status)
		_, _ = w.Write([]byte(a.body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func deviceCode(expiresIn, interval int) answer {
	body, _ := json.Marshal(map[string]any{
		"device_code":               "device-secret",
		"user_code":                 "ABCD-EFGH",
		"verification_uri":          "https://registry.example.com/device",
		"verification_uri_complete": "https://registry.example.com/device?user_code=ABCD-EFGH",
		"expires_in":                expiresIn,
		"interval":                  interval,
	})
	return answer{http.StatusOK, "application/json", string(body)}
}

func runFlow(t *testing.T, baseURL string, client *http.Client) (string, *fakeClock, *DeviceCode, error) {
	t.Helper()
	clock := &fakeClock{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	var prompted *DeviceCode
	token, err := DeviceFlow{
		BaseURL: baseURL,
		Client:  client,
		Now:     clock.Now,
		Sleep:   clock.Sleep,
		Prompt:  func(c DeviceCode) { prompted = &c },
	}.Run(context.Background())
	if err != nil && strings.Contains(err.Error(), "device-secret") {
		t.Errorf("error %v reveals the device code", err)
	}
	return token, clock, prompted, err
}

func TestDeviceFlowSucceedsAfterPending(t *testing.T) {
	srv := fakeRegistry(t, deviceCode(600, 5), oauthErr("authorization_pending"), oauthErr("authorization_pending"), granted)

	token, clock, prompted, err := runFlow(t, srv.URL+"/", srv.Client())
	if err != nil || token != "odp_pat_secret" {
		t.Fatalf("got %q, %v", token, err)
	}
	if prompted == nil || prompted.UserCode != "ABCD-EFGH" || prompted.VerificationURIComplete == "" {
		t.Fatalf("prompted %+v", prompted)
	}
	if len(clock.slept) != 3 || clock.slept[0] != 5*time.Second || clock.slept[2] != 5*time.Second {
		t.Fatalf("slept %v, want three polls 5s apart", clock.slept)
	}
}

func TestDeviceFlowSlowDownRaisesInterval(t *testing.T) {
	srv := fakeRegistry(t, deviceCode(600, 5), oauthErr("slow_down"), oauthErr("authorization_pending"), oauthErr("slow_down"), granted)

	token, clock, _, err := runFlow(t, srv.URL, srv.Client())
	if err != nil || token != "odp_pat_secret" {
		t.Fatalf("got %q, %v", token, err)
	}
	want := []time.Duration{5 * time.Second, 10 * time.Second, 10 * time.Second, 15 * time.Second}
	if len(clock.slept) != len(want) {
		t.Fatalf("slept %v, want %v", clock.slept, want)
	}
	for i := range want {
		if clock.slept[i] != want[i] {
			t.Fatalf("slept %v, want %v", clock.slept, want)
		}
	}
}

func TestDeviceFlowStopsAtExpiry(t *testing.T) {
	srv := fakeRegistry(t, deviceCode(12, 5), oauthErr("authorization_pending"))

	_, clock, _, err := runFlow(t, srv.URL, srv.Client())
	if err == nil || !strings.Contains(err.Error(), "run odoopack login again") {
		t.Fatalf("got error %v, want the code to expire", err)
	}
	if len(clock.slept) != 3 {
		t.Fatalf("slept %v, want to stop after 12s", clock.slept)
	}
}

func TestDeviceFlowErrors(t *testing.T) {
	for _, tc := range []struct {
		name  string
		code  answer
		token answer
		want  string
	}{
		{"denied", deviceCode(600, 5), oauthErr("access_denied"), "denied"},
		{"expired", deviceCode(600, 5), oauthErr("expired_token"), "run odoopack login again"},
		{"invalid client on token", deviceCode(600, 5), oauthErr("invalid_client"), "does not accept odoopack as a client"},
		{"invalid client on code", oauthErr("invalid_client"), granted, "does not accept odoopack as a client"},
		{"invalid grant", deviceCode(600, 5), oauthErr("invalid_grant"), "invalid_grant: described"},
		{"server error", answer{http.StatusServiceUnavailable, "application/problem+json", `{"title":"Service Unavailable","status":503,"detail":"database unavailable"}`}, granted, "503 Service Unavailable: database unavailable"},
		{"server error on token", deviceCode(600, 5), answer{http.StatusInternalServerError, "text/plain", "boom"}, "500 Internal Server Error"},
		{"incomplete code", answer{http.StatusOK, "application/json", `{"user_code":"ABCD-EFGH"}`}, granted, "incomplete device code"},
		{"not bearer", deviceCode(600, 5), answer{http.StatusOK, "application/json", `{"access_token":"x","token_type":"mac"}`}, "without a bearer token"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := fakeRegistry(t, tc.code, tc.token)
			token, _, _, err := runFlow(t, srv.URL, srv.Client())
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %q, %v, want an error containing %q", token, err, tc.want)
			}
		})
	}
}

func TestDeviceFlowRefusesPlainHTTP(t *testing.T) {
	requested := false
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		requested = true
		return nil, http.ErrHandlerTimeout
	})}

	_, _, prompted, err := runFlow(t, "http://registry.example.com", client)
	if err == nil || !strings.Contains(err.Error(), "refusing to sign in to http://registry.example.com over http") || !strings.Contains(err.Error(), "plain http is only allowed for localhost") {
		t.Fatalf("got error %v, want plain http refused", err)
	}
	if requested || prompted != nil {
		t.Fatal("the registry was requested")
	}
}

func TestDeviceFlowStopsOnCancel(t *testing.T) {
	srv := fakeRegistry(t, deviceCode(600, 5), oauthErr("authorization_pending"))
	ctx, cancel := context.WithCancel(context.Background())
	clock := &fakeClock{}
	_, err := DeviceFlow{
		BaseURL: srv.URL,
		Client:  srv.Client(),
		Now:     clock.Now,
		Sleep:   clock.Sleep,
		Prompt:  func(DeviceCode) { cancel() },
	}.Run(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got error %v, want context.Canceled", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDeviceFlowRefusesCredentialsInURL(t *testing.T) {
	for _, raw := range []string{"https://acme:secret@registry.example.com", "https://registry.example.com/?token=secret", "registry.example.com"} {
		_, _, _, err := runFlow(t, raw, http.DefaultClient)
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: got error %v, want a refusal without the credentials", raw, err)
		}
	}
}
