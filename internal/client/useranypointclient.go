package client

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"time"
)

// UserAnypointClient represents the Anypoint API client using user credentials (password grant)
type UserAnypointClient struct {
	BaseURL      string
	ClientID     string
	ClientSecret string
	Username     string
	Password     string
	HTTPClient   *http.Client
	Token        string
	OrgID        string
	Cache        *ResponseCache
}

// UserClientConfig represents the configuration for the UserAnypointClient.
// Token and OrgID are populated on the first NewUserAnypointClient call and
// reused by all subsequent calls within the same terraform apply.
// mu guards Token and OrgID against concurrent writes.
// Cache provides per-apply response caching for expensive lookup calls
// (ListAvailableRoles, ListOrgUsers, ListTeams) so that N resources sharing
// this config do not each fire redundant API calls for the same catalog data.
type UserClientConfig struct {
	BaseURL      string
	ClientID     string
	ClientSecret string
	Username     string
	Password     string
	Timeout      int
	// UserAgent is stamped on every outbound request so the Anypoint backend can
	// attribute API traffic to this provider and its version. May be empty.
	UserAgent     string
	mu            sync.Mutex
	Token         string
	OrgID         string
	orgLookupDone bool
	Cache         *ResponseCache
}

// NewUserAnypointClient creates an Anypoint API client for the resources that historically
// only supported password grant (Environment, Organization). It selects the grant by whether
// a username/password resolves: password grant (auth_type = "user") when both are set,
// client_credentials grant (auth_type = "connected_app", the default) when neither is.
func NewUserAnypointClient(config *UserClientConfig) (*UserAnypointClient, error) {
	// Username/password are only required for the password grant (auth_type = "user").
	// The provider-level Configure already folds in ANYPOINT_USERNAME / ANYPOINT_PASSWORD
	// before we get here, so config.Username / config.Password may be non-empty via either
	// the provider block or those env vars. As a final safety net we also honor
	// ANYPOINT_ADMIN_USERNAME / ANYPOINT_ADMIN_PASSWORD for call sites that bypass the
	// provider-level resolution. If neither resolves we fall back to the client_credentials
	// grant — the expected path for auth_type = "connected_app" (the documented default).
	username := config.Username
	if username == "" {
		username = os.Getenv("ANYPOINT_ADMIN_USERNAME")
	}

	password := config.Password
	if password == "" {
		password = os.Getenv("ANYPOINT_ADMIN_PASSWORD")
	}

	config.mu.Lock()
	providedToken, providedOrg, lookedUp := config.Token, config.OrgID, config.orgLookupDone
	config.mu.Unlock()

	// Password grant needs both halves. Having exactly one is a configuration mistake;
	// having neither is the valid client_credentials path and must not error here.
	// A caller-supplied bearer token skips this check and the login call.
	if providedToken == "" && (username == "") != (password == "") {
		return nil, fmt.Errorf("username and password must be set together for password grant auth " +
			"(set both on the provider configuration, or via ANYPOINT_USERNAME/ANYPOINT_PASSWORD or " +
			"ANYPOINT_ADMIN_USERNAME/ANYPOINT_ADMIN_PASSWORD) — or leave both unset to use client_credentials grant")
	}

	baseURL := config.BaseURL
	if baseURL == "" {
		baseURL = "https://anypoint.mulesoft.com"
	}
	timeout := 10 * time.Minute
	if config.Timeout > 0 {
		timeout = time.Duration(config.Timeout) * time.Second
	}

	// Ensure cache is initialized (nil-safe for tests that don't set it)
	cache := config.Cache
	if cache == nil {
		cache = NewResponseCache()
		config.Cache = cache
	}

	c := &UserAnypointClient{
		BaseURL:      baseURL,
		ClientID:     config.ClientID,
		ClientSecret: config.ClientSecret,
		Username:     username,
		Password:     password,
		HTTPClient: &http.Client{
			Timeout: timeout,
		},
		Cache: cache,
	}
	// Stamp the provider User-Agent on every request this client makes,
	// including the authentication call below.
	withUserAgent(c.HTTPClient, config.UserAgent)

	if providedToken != "" {
		c.Token = providedToken
		c.OrgID = providedOrg
		if c.OrgID == "" && !lookedUp {
			err := c.resolveOrg()
			config.mu.Lock()
			config.orgLookupDone = true
			if err == nil && config.OrgID == "" {
				config.OrgID = c.OrgID
			} else if config.OrgID != "" {
				c.OrgID = config.OrgID
			} else {
				c.OrgID = ""
			}
			config.mu.Unlock()
		}
		return c, nil
	}

	if config.ClientID == "" {
		return nil, fmt.Errorf("client_id is required")
	}
	if config.ClientSecret == "" {
		return nil, fmt.Errorf("client_secret is required")
	}

	if err := c.authenticate(); err != nil {
		return nil, fmt.Errorf("failed to authenticate user: %w", err)
	}

	config.mu.Lock()
	if config.Token == "" {
		config.Token = c.Token
		config.OrgID = c.OrgID
	}
	config.mu.Unlock()

	return c, nil
}

// authenticate obtains an access token and resolves the caller's org.
//
// It first hits the OAuth2 token endpoint via authenticateOAuth2, which uses the password
// grant when a username is set and the client_credentials grant otherwise (auth_type =
// "connected_app", the documented default). For password grant the resulting token can be
// opaque on production Anypoint and unable to read /accounts/api/me, so user auth falls back
// to /accounts/login which always returns a user-context token. client_credentials has no
// such fallback — there is no user to log in as — so it errors instead.
func (c *UserAnypointClient) authenticate() error {
	token, err := c.authenticateOAuth2()
	if err == nil {
		c.Token = token
		if orgErr := c.resolveOrg(); orgErr == nil {
			return nil
		} else if c.Username == "" {
			// client_credentials token that cannot identify its org — nothing to fall back to.
			return fmt.Errorf("failed to resolve organization for client_credentials token: %w", orgErr)
		}
		// OAuth2 token didn't work for /me — fall through to the login endpoint.
	} else if c.Username == "" {
		// client_credentials grant itself failed — no user login fallback is possible.
		return err
	}

	// Fallback: use /accounts/login (always returns tokens with user context)
	loginToken, loginErr := c.authenticateLogin()
	if loginErr != nil {
		if err != nil {
			return fmt.Errorf("OAuth2 password grant failed (%v) and login fallback also failed: %w", err, loginErr)
		}
		return fmt.Errorf("login authentication failed: %w", loginErr)
	}
	c.Token = loginToken

	if orgErr := c.resolveOrg(); orgErr != nil {
		return orgErr
	}

	return nil
}

// resolveOrg reads the caller identity for the current token and stores its org.
func (c *UserAnypointClient) resolveOrg() error {
	me, err := c.getMe()
	if err != nil {
		return fmt.Errorf("failed to get user info: %w", err)
	}
	orgID, err := c.extractOrgID(me)
	if err != nil {
		return fmt.Errorf("failed to extract organization ID: %w", err)
	}
	c.OrgID = orgID
	return nil
}

// authenticateOAuth2 runs the OAuth2 token endpoint. It uses the password grant when a
// username is set ("acts on behalf of user" connected app / auth_type = "user") and the
// client_credentials grant otherwise ("acts on its own behalf" connected app /
// auth_type = "connected_app"), mirroring AnypointClient.authenticateOAuth2.
func (c *UserAnypointClient) authenticateOAuth2() (string, error) {
	authURL := fmt.Sprintf("%s/accounts/api/v2/oauth2/token", c.BaseURL)

	authData := map[string]string{
		"client_id":     c.ClientID,
		"client_secret": c.ClientSecret,
	}
	if c.Username != "" {
		authData["grant_type"] = "password"
		authData["username"] = c.Username
		authData["password"] = c.Password
	} else {
		authData["grant_type"] = "client_credentials"
	}

	jsonData, err := json.Marshal(authData)
	if err != nil {
		return "", fmt.Errorf("failed to marshal auth data: %w", err)
	}

	req, err := http.NewRequest("POST", authURL, bytes.NewBuffer(jsonData))
	if err != nil {
		return "", fmt.Errorf("failed to create auth request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to send auth request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("user authentication failed with status %d: %s", resp.StatusCode, string(body))
	}

	var authResp map[string]interface{}
	if decodeErr := json.NewDecoder(resp.Body).Decode(&authResp); decodeErr != nil {
		return "", fmt.Errorf("failed to decode auth response: %w", decodeErr)
	}

	if token, ok := authResp["access_token"].(string); ok {
		return token, nil
	}
	return "", fmt.Errorf("no access token found in response")
}

// authenticateLogin uses the /accounts/login endpoint as a fallback.
// This always returns tokens with full user context on all Anypoint environments.
func (c *UserAnypointClient) authenticateLogin() (string, error) {
	loginURL := fmt.Sprintf("%s/accounts/login", c.BaseURL)

	loginData := map[string]string{
		"username": c.Username,
		"password": c.Password,
	}

	jsonData, err := json.Marshal(loginData)
	if err != nil {
		return "", fmt.Errorf("failed to marshal login data: %w", err)
	}

	req, err := http.NewRequest("POST", loginURL, bytes.NewBuffer(jsonData))
	if err != nil {
		return "", fmt.Errorf("failed to create login request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("failed to send login request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("login failed with status %d: %s", resp.StatusCode, string(body))
	}

	var loginResp map[string]interface{}
	if decodeErr := json.NewDecoder(resp.Body).Decode(&loginResp); decodeErr != nil {
		return "", fmt.Errorf("failed to decode login response: %w", decodeErr)
	}

	if token, ok := loginResp["access_token"].(string); ok {
		return token, nil
	}
	return "", fmt.Errorf("no access token found in login response")
}

func (c *UserAnypointClient) extractOrgID(me map[string]interface{}) (string, error) {
	return ExtractOrgID(me)
}

func (c *UserAnypointClient) getMe() (map[string]interface{}, error) {
	return GetMe(c.HTTPClient, c.BaseURL, c.Token)
}

// SwitchOrganization allows switching to a different organization context
func (c *UserAnypointClient) SwitchOrganization(orgID string) error {
	// Verify the user has access to this organization
	me, err := c.getMe()
	if err != nil {
		return fmt.Errorf("failed to get user info: %w", err)
	}

	hasAccess := false
	if user, ok := me["user"].(map[string]interface{}); ok {
		if memberOrgs, ok := user["memberOfOrganizations"].([]interface{}); ok {
			for _, orgInterface := range memberOrgs {
				if org, ok := orgInterface.(map[string]interface{}); ok {
					if id, ok := org["id"].(string); ok && id == orgID {
						hasAccess = true
						break
					}
				}
			}
		}
	}

	if !hasAccess {
		return fmt.Errorf("user does not have access to organization %s", orgID)
	}

	c.OrgID = orgID
	return nil
}

// GetAccessibleOrganizations returns a list of organizations the user has access to
func (c *UserAnypointClient) GetAccessibleOrganizations() ([]map[string]string, error) {
	me, err := c.getMe()
	if err != nil {
		return nil, fmt.Errorf("failed to get user info: %w", err)
	}

	var organizations []map[string]string

	if user, ok := me["user"].(map[string]interface{}); ok {
		if memberOrgs, ok := user["memberOfOrganizations"].([]interface{}); ok {
			for _, orgInterface := range memberOrgs {
				if org, ok := orgInterface.(map[string]interface{}); ok {
					orgInfo := map[string]string{}
					if id, ok := org["id"].(string); ok {
						orgInfo["id"] = id
					}
					if name, ok := org["name"].(string); ok {
						orgInfo["name"] = name
					}
					if len(orgInfo) > 0 {
						organizations = append(organizations, orgInfo)
					}
				}
			}
		}
	}

	return organizations, nil
}
