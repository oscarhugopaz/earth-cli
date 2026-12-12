// Package supabase is a small client for the Supabase Auth and PostgREST APIs.
// It deliberately has no dependency on the Supabase SDK.
package supabase

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Client talks to one Supabase project with the publishable/anon key and, for
// authenticated requests, a user access token.
type Client struct {
	baseURL     string
	anonKey     string
	accessToken string
	http        *http.Client
}

// AuthSession is the subset of a Supabase Auth session Earthwatch needs.
type AuthSession struct {
	AccessToken  string
	RefreshToken string
	ExpiresAt    time.Time
	UserID       string
	Email        string
}

type authResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	User         struct {
		ID    string `json:"id"`
		Email string `json:"email"`
	} `json:"user"`
}

// New builds a client for a project URL and its anon/publishable key.
func New(baseURL, anonKey string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		anonKey: anonKey,
		http:    &http.Client{Timeout: 30 * time.Second},
	}
}

// SetAccessToken sets the user token used for authenticated requests.
func (c *Client) SetAccessToken(token string) {
	c.accessToken = strings.TrimSpace(token)
}

func (c *Client) authorization() string {
	if c.accessToken != "" {
		return c.accessToken
	}
	return c.anonKey
}

func (c *Client) do(ctx context.Context, method, path string, body any, prefer string) ([]byte, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("encode Supabase request: %w", err)
		}
		reader = bytes.NewReader(data)
	}

	request, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return nil, fmt.Errorf("build Supabase request: %w", err)
	}
	request.Header.Set("apikey", c.anonKey)
	request.Header.Set("Authorization", "Bearer "+c.authorization())
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if prefer != "" {
		request.Header.Set("Prefer", prefer)
	}

	response, err := c.http.Do(request)
	if err != nil {
		return nil, fmt.Errorf("supabase request failed: %w", err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, fmt.Errorf("read Supabase response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		detail := strings.TrimSpace(string(data))
		if len(detail) > 500 {
			detail = detail[:500]
		}
		if detail == "" {
			detail = http.StatusText(response.StatusCode)
		}
		return nil, fmt.Errorf("supabase HTTP %d: %s", response.StatusCode, detail)
	}
	return data, nil
}

// SendOTP asks Supabase to email a magic link or OTP. create_user allows a new
// user to start from the CLI.
func (c *Client) SendOTP(ctx context.Context, email string) error {
	_, err := c.do(ctx, http.MethodPost, "/auth/v1/otp", map[string]any{
		"email":       email,
		"create_user": true,
	}, "")
	return err
}

// Verify accepts a 6-digit code, a magic-link URL, a redirect URL containing
// access/refresh tokens, or a raw token/token hash.
func (c *Client) Verify(ctx context.Context, email, input string) (AuthSession, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return AuthSession{}, fmt.Errorf("empty verification input")
	}

	if strings.Contains(input, "http://") || strings.Contains(input, "https://") {
		parsed, err := url.Parse(input)
		if err != nil {
			return AuthSession{}, fmt.Errorf("parse magic link: %w", err)
		}
		values := parsed.Query()
		if fragment := parsed.Fragment; fragment != "" {
			if fragmentValues, err := url.ParseQuery(fragment); err == nil {
				for key, value := range fragmentValues {
					values[key] = value
				}
			}
		}
		if values.Get("access_token") != "" && values.Get("refresh_token") != "" {
			return sessionFromValues(values), nil
		}
		if values.Get("token_hash") == "" && values.Get("token") == "" {
			return AuthSession{}, fmt.Errorf("the URL has no token or token_hash")
		}
		return c.verifyMagicLinkURL(ctx, parsed.String())
	}

	if isDigits(input, 6) {
		if strings.TrimSpace(email) == "" {
			return AuthSession{}, fmt.Errorf("an email is required to verify a 6-digit code")
		}
		return c.verify(ctx, map[string]any{
			"type":  "email",
			"email": email,
			"token": input,
		})
	}

	return c.verifyMagicLinkURL(ctx, c.baseURL+"/auth/v1/verify?type=magiclink&token="+url.QueryEscape(input))
}

func (c *Client) verifyMagicLinkURL(ctx context.Context, rawURL string) (AuthSession, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return AuthSession{}, fmt.Errorf("build magic link request: %w", err)
	}
	request.Header.Set("apikey", c.anonKey)
	request.Header.Set("Authorization", "Bearer "+c.anonKey)

	client := *c.http
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	response, err := client.Do(request)
	if err != nil {
		return AuthSession{}, fmt.Errorf("verify magic link: %w", err)
	}
	defer response.Body.Close()
	data, _ := io.ReadAll(response.Body)

	if response.StatusCode >= 300 && response.StatusCode < 400 {
		location := response.Header.Get("Location")
		if location == "" {
			return AuthSession{}, fmt.Errorf("supabase redirected without a Location header")
		}
		resolved, err := request.URL.Parse(location)
		if err != nil {
			return AuthSession{}, fmt.Errorf("parse magic link redirect: %w", err)
		}
		if session, ok := sessionFromURL(resolved.String()); ok {
			return session, nil
		}
		return AuthSession{}, fmt.Errorf("the magic link redirected without access tokens; open the link and paste the final URL")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		detail := strings.TrimSpace(string(data))
		if len(detail) > 500 {
			detail = detail[:500]
		}
		return AuthSession{}, fmt.Errorf("supabase HTTP %d: %s", response.StatusCode, detail)
	}

	var auth authResponse
	if err := json.Unmarshal(data, &auth); err != nil {
		return AuthSession{}, fmt.Errorf("decode magic link session: %w", err)
	}
	return sessionFromResponse(auth)
}

func sessionFromURL(rawURL string) (AuthSession, bool) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return AuthSession{}, false
	}
	values := parsed.Query()
	if fragment := parsed.Fragment; fragment != "" {
		if fragmentValues, err := url.ParseQuery(fragment); err == nil {
			for key, value := range fragmentValues {
				values[key] = value
			}
		}
	}
	if values.Get("access_token") == "" || values.Get("refresh_token") == "" {
		return AuthSession{}, false
	}
	return sessionFromValues(values), true
}

func (c *Client) verify(ctx context.Context, body map[string]any) (AuthSession, error) {
	data, err := c.do(ctx, http.MethodPost, "/auth/v1/verify", body, "")
	if err != nil {
		return AuthSession{}, err
	}
	var response authResponse
	if err := json.Unmarshal(data, &response); err != nil {
		return AuthSession{}, fmt.Errorf("decode Supabase auth response: %w", err)
	}
	return sessionFromResponse(response)
}

// Refresh exchanges a refresh token for a new session.
func (c *Client) Refresh(ctx context.Context, refreshToken string) (AuthSession, error) {
	data, err := c.do(ctx, http.MethodPost, "/auth/v1/token?grant_type=refresh_token", map[string]any{
		"refresh_token": refreshToken,
	}, "")
	if err != nil {
		return AuthSession{}, err
	}
	var response authResponse
	if err := json.Unmarshal(data, &response); err != nil {
		return AuthSession{}, fmt.Errorf("decode Supabase refresh response: %w", err)
	}
	return sessionFromResponse(response)
}

// User returns the authenticated user's id and email.
func (c *Client) User(ctx context.Context) (string, string, error) {
	data, err := c.do(ctx, http.MethodGet, "/auth/v1/user", nil, "")
	if err != nil {
		return "", "", err
	}
	var response struct {
		ID    string `json:"id"`
		Email string `json:"email"`
	}
	if err := json.Unmarshal(data, &response); err != nil {
		return "", "", fmt.Errorf("decode Supabase user: %w", err)
	}
	return response.ID, response.Email, nil
}

// REST performs a PostgREST request. path starts with /rest/v1/.
func (c *Client) REST(ctx context.Context, method, path string, body any, prefer string) ([]byte, error) {
	if !strings.HasPrefix(path, "/rest/v1/") {
		return nil, fmt.Errorf("REST path must start with /rest/v1/")
	}
	return c.do(ctx, method, path, body, prefer)
}

// InvokeFunction calls an Edge Function with the current user token. Function
// runs can take longer than a regular REST call, so it uses its own timeout.
func (c *Client) InvokeFunction(ctx context.Context, name string, body any) ([]byte, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("encode function request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/functions/v1/"+name, bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("build function request: %w", err)
	}
	request.Header.Set("apikey", c.anonKey)
	request.Header.Set("Authorization", "Bearer "+c.authorization())
	request.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 3 * time.Minute}
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("function request failed: %w", err)
	}
	defer response.Body.Close()
	responseData, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, fmt.Errorf("read function response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		detail := strings.TrimSpace(string(responseData))
		if len(detail) > 500 {
			detail = detail[:500]
		}
		if detail == "" {
			detail = http.StatusText(response.StatusCode)
		}
		return nil, fmt.Errorf("function HTTP %d: %s", response.StatusCode, detail)
	}
	return responseData, nil
}

func sessionFromResponse(response authResponse) (AuthSession, error) {
	if response.AccessToken == "" || response.RefreshToken == "" {
		return AuthSession{}, fmt.Errorf("supabase returned an incomplete session")
	}
	expiresIn := response.ExpiresIn
	if expiresIn <= 0 {
		expiresIn = 3600
	}
	return AuthSession{
		AccessToken:  response.AccessToken,
		RefreshToken: response.RefreshToken,
		ExpiresAt:    time.Now().UTC().Add(time.Duration(expiresIn) * time.Second),
		UserID:       response.User.ID,
		Email:        response.User.Email,
	}, nil
}

func sessionFromValues(values url.Values) AuthSession {
	expiresIn, _ := strconv.Atoi(values.Get("expires_in"))
	if expiresIn <= 0 {
		expiresIn = 3600
	}
	return AuthSession{
		AccessToken:  values.Get("access_token"),
		RefreshToken: values.Get("refresh_token"),
		ExpiresAt:    time.Now().UTC().Add(time.Duration(expiresIn) * time.Second),
	}
}

func isDigits(value string, length int) bool {
	if len(value) != length {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}
