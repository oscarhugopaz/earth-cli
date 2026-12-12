package supabase

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSendOTP(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth/v1/otp" {
			t.Fatalf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("apikey"); got != "anon" {
			t.Fatalf("apikey = %q", got)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if body["email"] != "user@example.com" || body["create_user"] != true {
			t.Fatalf("body = %+v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{}`))
	}))
	defer server.Close()

	if err := New(server.URL, "anon").SendOTP(context.Background(), "user@example.com"); err != nil {
		t.Fatalf("SendOTP: %v", err)
	}
}

func TestVerifyCode(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth/v1/verify" {
			t.Fatalf("path = %q", r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if body["type"] != "email" || body["email"] != "user@example.com" || body["token"] != "123456" {
			t.Fatalf("body = %+v", body)
		}
		w.Write([]byte(`{"access_token":"access","refresh_token":"refresh","expires_in":3600,"user":{"id":"user-id","email":"user@example.com"}}`))
	}))
	defer server.Close()

	session, err := New(server.URL, "anon").Verify(context.Background(), "user@example.com", "123456")
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if session.AccessToken != "access" || session.RefreshToken != "refresh" || session.UserID != "user-id" {
		t.Fatalf("session = %+v", session)
	}
}

func TestVerifyRedirectURL(t *testing.T) {
	client := New("http://127.0.0.1:1", "anon")
	session, err := client.Verify(context.Background(), "", "https://app.example/#access_token=a&refresh_token=r&expires_in=60")
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if session.AccessToken != "a" || session.RefreshToken != "r" {
		t.Fatalf("session = %+v", session)
	}
}

func TestVerifyMagicLink(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Fatalf("method = %q", r.Method)
		}
		if r.URL.Path != "/auth/v1/verify" {
			t.Fatalf("path = %q", r.URL.Path)
		}
		if r.URL.Query().Get("type") != "magiclink" || r.URL.Query().Get("token") != "token" {
			t.Fatalf("query = %s", r.URL.RawQuery)
		}
		if got := r.Header.Get("apikey"); got != "anon" {
			t.Fatalf("apikey = %q", got)
		}
		w.Write([]byte(`{"access_token":"a","refresh_token":"r","expires_in":60}`))
	}))
	defer server.Close()

	session, err := New(server.URL, "anon").Verify(context.Background(), "", server.URL+"/auth/v1/verify?token=token&type=magiclink")
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if session.AccessToken != "a" || session.RefreshToken != "r" {
		t.Fatalf("session = %+v", session)
	}
}

func TestVerifyMagicLinkRedirect(t *testing.T) {
	var serverURL string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, serverURL+"/#access_token=a&refresh_token=r&expires_in=60", http.StatusFound)
	}))
	defer server.Close()
	serverURL = server.URL

	session, err := New(server.URL, "anon").Verify(context.Background(), "", server.URL+"/auth/v1/verify?token=token&type=magiclink")
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if session.AccessToken != "a" || session.RefreshToken != "r" {
		t.Fatalf("session = %+v", session)
	}
}

func TestRefresh(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth/v1/token" || r.URL.Query().Get("grant_type") != "refresh_token" {
			t.Fatalf("url = %s", r.URL.String())
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if body["refresh_token"] != "refresh" {
			t.Fatalf("body = %+v", body)
		}
		w.Write([]byte(`{"access_token":"new-access","refresh_token":"new-refresh","expires_in":3600}`))
	}))
	defer server.Close()

	session, err := New(server.URL, "anon").Refresh(context.Background(), "refresh")
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if session.AccessToken != "new-access" || session.RefreshToken != "new-refresh" {
		t.Fatalf("session = %+v", session)
	}
}

func TestREST(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/v1/watches" || r.URL.Query().Get("select") != "id" {
			t.Fatalf("url = %s", r.URL.String())
		}
		if got := r.Header.Get("Authorization"); got != "Bearer access" {
			t.Fatalf("authorization = %q", got)
		}
		if got := r.Header.Get("Prefer"); got != "return=representation" {
			t.Fatalf("prefer = %q", got)
		}
		w.Write([]byte(`[{"id":"w1"}]`))
	}))
	defer server.Close()

	client := New(server.URL, "anon")
	client.SetAccessToken("access")
	data, err := client.REST(context.Background(), http.MethodGet, "/rest/v1/watches?select=id", nil, "return=representation")
	if err != nil {
		t.Fatalf("REST: %v", err)
	}
	if strings.TrimSpace(string(data)) != `[{"id":"w1"}]` {
		t.Fatalf("data = %s", data)
	}
}

func TestRESTError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"message":"denied"}`, http.StatusForbidden)
	}))
	defer server.Close()

	_, err := New(server.URL, "anon").REST(context.Background(), http.MethodGet, "/rest/v1/watches", nil, "")
	if err == nil || !strings.Contains(err.Error(), "403") || !strings.Contains(err.Error(), "denied") {
		t.Fatalf("error = %v", err)
	}
}

func TestUser(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth/v1/user" {
			t.Fatalf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer access" {
			t.Fatalf("authorization = %q", got)
		}
		w.Write([]byte(`{"id":"user-id","email":"user@example.com"}`))
	}))
	defer server.Close()

	client := New(server.URL, "anon")
	client.SetAccessToken("access")
	id, email, err := client.User(context.Background())
	if err != nil {
		t.Fatalf("User: %v", err)
	}
	if id != "user-id" || email != "user@example.com" {
		t.Fatalf("user = %q/%q", id, email)
	}
}

func TestInvokeFunction(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/functions/v1/run-watches" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer access" {
			t.Fatalf("authorization = %q", got)
		}
		if got := r.Header.Get("apikey"); got != "anon" {
			t.Fatalf("apikey = %q", got)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		if body["mode"] != "run-watch" || body["slug"] != "vineyard" {
			t.Fatalf("body = %+v", body)
		}
		w.Write([]byte(`{"mode":"run-watch","results":[{"watch":"vineyard","status":"ok"}]}`))
	}))
	defer server.Close()

	client := New(server.URL, "anon")
	client.SetAccessToken("access")
	data, err := client.InvokeFunction(context.Background(), "run-watches", map[string]any{
		"mode": "run-watch",
		"slug": "vineyard",
	})
	if err != nil {
		t.Fatalf("InvokeFunction: %v", err)
	}
	if !strings.Contains(string(data), `"status":"ok"`) {
		t.Fatalf("data = %s", data)
	}
}

func TestInvokeFunctionError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"forbidden"}`, http.StatusForbidden)
	}))
	defer server.Close()

	_, err := New(server.URL, "anon").InvokeFunction(context.Background(), "run-watches", map[string]any{})
	if err == nil || !strings.Contains(err.Error(), "403") || !strings.Contains(err.Error(), "forbidden") {
		t.Fatalf("error = %v", err)
	}
}
