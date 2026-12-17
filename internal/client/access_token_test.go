package client

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A caller-supplied bearer token must be used as-is. The token endpoint is never
// called, client id and secret are not required, and /accounts/api/me is called
// once so resources that omit organization_id still have an org.
func TestNewAnypointClient_UsesProvidedAccessToken(t *testing.T) {
	var tokenCalls, meCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/accounts/api/v2/oauth2/token", "/accounts/login":
			tokenCalls++
			http.Error(w, "login must not be called", http.StatusInternalServerError)
		case "/accounts/api/me":
			meCalls++
			if got := r.Header.Get("Authorization"); got != "Bearer preset-token" {
				t.Errorf("Authorization = %q", got)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"user": map[string]any{"organization": map[string]any{"id": "org-from-token"}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfg := &Config{BaseURL: srv.URL, Token: "preset-token", Cache: NewResponseCache()}
	c, err := NewAnypointClient(cfg)
	if err != nil {
		t.Fatalf("NewAnypointClient: %v", err)
	}
	if c.Token != "preset-token" {
		t.Errorf("Token = %q", c.Token)
	}
	if c.OrgID != "org-from-token" || cfg.OrgID != "org-from-token" {
		t.Errorf("OrgID client=%q config=%q", c.OrgID, cfg.OrgID)
	}
	if tokenCalls != 0 {
		t.Errorf("token endpoint calls = %d, want 0", tokenCalls)
	}
	if meCalls != 1 {
		t.Errorf("/me calls = %d, want 1", meCalls)
	}

	// A second client in the same apply reuses the resolved org and does not call /me again.
	c2, err := NewAnypointClient(cfg)
	if err != nil {
		t.Fatalf("second NewAnypointClient: %v", err)
	}
	if c2.OrgID != "org-from-token" {
		t.Errorf("second OrgID = %q", c2.OrgID)
	}
	if meCalls != 1 {
		t.Errorf("/me calls after second client = %d, want 1", meCalls)
	}
}

func TestNewUserAnypointClient_UsesProvidedAccessToken(t *testing.T) {
	var tokenCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/accounts/api/v2/oauth2/token", "/accounts/login":
			tokenCalls++
			http.Error(w, "login must not be called", http.StatusInternalServerError)
		case "/accounts/api/me":
			if got := r.Header.Get("Authorization"); got != "Bearer user-token" {
				t.Errorf("Authorization = %q", got)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"user": map[string]any{"organization": map[string]any{"id": "org-user-token"}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// No client id, and a half-set username must not force the password-grant error.
	cfg := &UserClientConfig{BaseURL: srv.URL, Token: "user-token", Username: "stray", Cache: NewResponseCache()}
	c, err := NewUserAnypointClient(cfg)
	if err != nil {
		t.Fatalf("NewUserAnypointClient: %v", err)
	}
	if c.Token != "user-token" || c.OrgID != "org-user-token" {
		t.Errorf("Token=%q OrgID=%q", c.Token, c.OrgID)
	}
	if tokenCalls != 0 {
		t.Errorf("token endpoint calls = %d, want 0", tokenCalls)
	}
}

func TestNewAnypointClient_AccessTokenSurvivesMeFailure(t *testing.T) {
	var meCalls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/accounts/api/me" {
			meCalls++
			http.Error(w, "no profile", http.StatusUnauthorized)
			return
		}
		http.Error(w, "unexpected "+r.URL.Path, http.StatusInternalServerError)
	}))
	defer srv.Close()

	cfg := &Config{BaseURL: srv.URL, Token: "sso-token", Cache: NewResponseCache()}
	c, err := NewAnypointClient(cfg)
	if err != nil {
		t.Fatalf("NewAnypointClient: %v", err)
	}
	if c.Token != "sso-token" || c.OrgID != "" {
		t.Errorf("Token=%q OrgID=%q", c.Token, c.OrgID)
	}
	if _, err := NewAnypointClient(cfg); err != nil {
		t.Fatalf("second client: %v", err)
	}
	if meCalls != 1 {
		t.Errorf("/me calls = %d, want 1", meCalls)
	}
}
