package client

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func response(status int, header http.Header, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(body))}
}

var jsonHeader = http.Header{"Content-Type": {"application/json; charset=utf-8"}}

func TestDecode(t *testing.T) {
	got, err := Decode[*UserDto](response(200, jsonHeader, `{"id":"u1"}`), nil)
	if err != nil || got.ID != "u1" {
		t.Fatalf("got %+v, %v", got, err)
	}

	// The frontend answers unknown paths with its HTML index page.
	_, err = Decode[*UserDto](response(200, http.Header{"Content-Type": {"text/html"}}, "<html>"), nil)
	if err == nil || AsAPIError(err) != nil {
		t.Fatalf("want a non-API error for a non-JSON 2xx, got %v", err)
	}

	sent := errors.New("connection refused")
	if _, err := Decode[*UserDto](nil, sent); err != sent {
		t.Fatalf("want the transport error, got %v", err)
	}
}

func TestCheck(t *testing.T) {
	if err := Check(response(204, nil, ""), nil); err != nil {
		t.Fatal(err)
	}
}

func TestAPIError(t *testing.T) {
	header := http.Header{"Content-Type": {"application/problem+json"}, "Retry-After": {"30"}, "X-Request-Id": {"header-id"}}
	body := `{"title":"Bad Request","status":400,"detail":"LogoUrl must be a URL","code":"validation_failed",
		"errors":[{"field":"logoUrl","code":"url","message":"must be a URL"}],"details":{"property":"logoUrl"},"request_id":"body-id"}`
	err := fmt.Errorf("create client: %w", Check(response(400, header, body), nil))

	apiErr := AsAPIError(err)
	if apiErr == nil || apiErr.StatusCode != 400 || apiErr.Code != CodeValidationFailed ||
		apiErr.RequestID != "body-id" || apiErr.RetryAfter != 30*time.Second || apiErr.Details["property"] != "logoUrl" ||
		len(apiErr.FieldErrors) != 1 || apiErr.FieldErrors[0] != (FieldError{Field: "logoUrl", Code: "url", Message: "must be a URL"}) {
		t.Fatalf("got %+v", apiErr)
	}
	if !apiErr.HasFieldError("darkLogoUrl", "logoUrl") || apiErr.HasFieldError("name") {
		t.Fatal("HasFieldError doesn't match errors")
	}
	if want := "create client: pocket id: 400 LogoUrl must be a URL (code validation_failed, request ID body-id)"; err.Error() != want {
		t.Fatalf("got %q, want %q", err, want)
	}
}

func TestAPIErrorWithoutRequestID(t *testing.T) {
	apiErr := AsAPIError(Check(response(404, http.Header{"Content-Type": {"application/problem+json"}}, `{"detail":"User not found","code":"user_not_found"}`), nil))
	if want := "pocket id: 404 User not found (code user_not_found)"; apiErr == nil || apiErr.Error() != want {
		t.Fatalf("got %v, want %q", apiErr, want)
	}
}

func TestAPIErrorWithoutProblem(t *testing.T) {
	// A proxy's JSON, even if it looks like a problem, isn't Pocket ID's.
	for _, body := range []string{"<html>Bad Gateway</html>", `{"code":"internal_error","detail":"upstream down"}`} {
		header := http.Header{"Content-Type": {"application/json"}, "X-Request-Id": {"header-id"}}
		apiErr := AsAPIError(Check(response(502, header, body), nil))
		if apiErr == nil || apiErr.StatusCode != 502 || apiErr.Code != "" || apiErr.RequestID != "header-id" ||
			string(apiErr.Body) != body || apiErr.Error() != "pocket id: 502 Bad Gateway" {
			t.Fatalf("body %q: got %+v", body, apiErr)
		}
	}
}
