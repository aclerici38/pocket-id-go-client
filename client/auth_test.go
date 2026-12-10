package client

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestClientCredentials(t *testing.T) {
	var exchanges atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			fmt.Fprint(w, `{"issuer":"https://id.example.com"}`)
		case "/api/oidc/token":
			if id, secret, _ := r.BasicAuth(); id != "id" || secret != "secret" {
				w.WriteHeader(http.StatusUnauthorized)
				fmt.Fprint(w, `{"error":"invalid_client","error_description":"Client authentication failed"}`)
				return
			}
			if r.PostFormValue("grant_type") != "client_credentials" || r.PostFormValue("resource") != "https://id.example.com/api" {
				t.Errorf("invalid exchange: %v", r.PostForm)
			}
			fmt.Fprintf(w, `{"access_token":"t%d","token_type":"Bearer","expires_in":3600}`, exchanges.Add(1))
		default:
			if strings.HasSuffix(r.URL.Path, "/revoked") {
				w.WriteHeader(http.StatusUnauthorized)
			}
			if got, want := r.Header.Get("Authorization"), fmt.Sprintf("Bearer t%d", exchanges.Load()); got != want {
				t.Errorf("Authorization = %q, want %q", got, want)
			}
		}
	}))
	defer srv.Close()

	cc := NewClientCredentials(srv.URL, "id", "secret", nil)
	for range 2 {
		c, err := NewClient(srv.URL, WithClientCredentials(cc))
		if err != nil {
			t.Fatal(err)
		}
		if err := Check(c.GetUserByID(t.Context(), "u")); err != nil {
			t.Fatal(err)
		}
		cc.Invalidate()
		if err := Check(c.GetUserByID(t.Context(), "u")); err != nil {
			t.Fatal(err)
		}
	}
	if n := exchanges.Load(); n != 3 {
		t.Errorf("%d token exchanges, want 3", n)
	}

	// A rejected token is dropped, also when wrapping a client's own doer.
	c, _ := NewClient(srv.URL, WithHTTPClient(srv.Client()), WithClientCredentials(cc))
	if err := Check(c.GetUserByID(t.Context(), "revoked")); AsAPIError(err) == nil {
		t.Fatalf("revoked token: %v, want an *APIError", err)
	}
	if err := Check(c.GetUserByID(t.Context(), "u")); err != nil || exchanges.Load() != 4 {
		t.Errorf("after a 401: %v, %d token exchanges, want 4", err, exchanges.Load())
	}

	c, _ = NewClient(srv.URL, WithClientCredentials(NewClientCredentials(srv.URL, "id", "wrong", nil)))
	err := Check(c.GetUserByID(t.Context(), "u"))
	if apiErr := AsAPIError(err); apiErr == nil || apiErr.StatusCode != http.StatusUnauthorized ||
		apiErr.OAuthError != "invalid_client" || apiErr.Message != "Client authentication failed" {
		t.Errorf("wrong secret: %v, want a 401 *APIError for invalid_client", err)
	}

	// A request waiting on another's token fetch gives up with its context.
	c, _ = NewClient(srv.URL, WithClientCredentials(cc))
	cc.lock <- struct{}{}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Check(c.GetUserByID(ctx, "u")); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled wait: %v, want context.Canceled", err)
	}
}
