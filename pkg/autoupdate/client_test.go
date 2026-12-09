package autoupdate

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// newTestClient creates a client for a test server. The test server responds
// with the given status code and body for every request.
func newTestClient(t *testing.T, statusCode int, body string, handler func(*testing.T, *http.Request)) (*Client, *httptest.Server) {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if handler != nil {
			handler(t, r)
		}
		w.Header().Set(authenticationHeader, "refresh-token")
		w.WriteHeader(statusCode)
		if _, err := w.Write([]byte(body)); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)

	return &Client{url: server.URL + checkPath, client: server.Client()}, server
}

func TestCheckFileIDGood(t *testing.T) {
	var request *http.Request
	client, _ := newTestClient(t, http.StatusOK, `{"mediafile/7/id": 7, "mediafile/7/filename": "photo.jpg"}`, func(t *testing.T, r *http.Request) {
		request = r
	})

	headers := http.Header{}
	headers.Set("Cookie", "refreshId=bearer%20token")

	result, err := client.CheckFileID(context.Background(), 13, 7, headers)
	if err != nil {
		t.Fatal(err)
	}

	if !result.OK {
		t.Error("expected OK to be true")
	}
	if result.Filename != "photo.jpg" {
		t.Errorf("expected filename 'photo.jpg', got %q", result.Filename)
	}
	if result.Authentication != "refresh-token" {
		t.Errorf("expected authentication header 'refresh-token', got %q", result.Authentication)
	}

	if request == nil {
		t.Fatal("the server was not called")
	}
	if got := request.URL.Query().Get("user_id"); got != "13" {
		t.Errorf("expected user_id 13, got %q", got)
	}
	if got := request.URL.Query().Get("single"); got != "1" {
		t.Errorf("expected single 1, got %q", got)
	}
	// The cookie has to be forwarded. The filtering of the content headers
	// is tested in TestFilterHeaders.
	if request.Header.Get("Cookie") == "" {
		t.Error("expected the cookie header to be forwarded")
	}
	if request.Header.Get("Content-Type") != "application/json" {
		t.Errorf("expected content type 'application/json', got %q", request.Header.Get("Content-Type"))
	}
}

func TestCheckFileIDNoPermissions(t *testing.T) {
	client, _ := newTestClient(t, http.StatusOK, `{}`, nil)

	result, err := client.CheckFileID(context.Background(), 13, 7, http.Header{})
	if err != nil {
		t.Fatal(err)
	}

	if result.OK {
		t.Error("expected OK to be false")
	}
	if result.Authentication != "refresh-token" {
		t.Errorf("expected the authentication header to be returned, got %q", result.Authentication)
	}
}

func TestCheckFileIDWrongID(t *testing.T) {
	client, _ := newTestClient(t, http.StatusOK, `{"mediafile/8/id": 8, "mediafile/8/filename": "photo.jpg"}`, nil)

	result, err := client.CheckFileID(context.Background(), 13, 7, http.Header{})
	if err != nil {
		t.Fatal(err)
	}

	if result.OK {
		t.Error("expected OK to be false")
	}
}

func TestCheckFileIDMissingFilename(t *testing.T) {
	client, _ := newTestClient(t, http.StatusOK, `{"mediafile/7/id": 7}`, nil)

	if _, err := client.CheckFileID(context.Background(), 13, 7, http.Header{}); err == nil {
		t.Error("expected an error for a missing filename")
	}
}

func TestCheckFileIDInvalidResponses(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		body       string
	}{
		{"internal server error", http.StatusInternalServerError, `""`},
		{"invalid json", http.StatusOK, `not json`},
		{"json but no object", http.StatusOK, `[1, 2]`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, _ := newTestClient(t, tt.statusCode, tt.body, nil)

			if _, err := client.CheckFileID(context.Background(), 13, 7, http.Header{}); err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestCheckFileIDServerUnreachable(t *testing.T) {
	client, server := newTestClient(t, http.StatusOK, `{}`, nil)
	server.Close()

	if _, err := client.CheckFileID(context.Background(), 13, 7, http.Header{}); err == nil {
		t.Error("expected an error")
	}
}

func TestCheckMeetingMediafileGood(t *testing.T) {
	client, _ := newTestClient(t, http.StatusOK, `{"meeting_mediafile/3/id": 3, "meeting_mediafile/3/mediafile_id": 7, "mediafile/7/filename": "photo.jpg"}`, nil)

	result, err := client.CheckMeetingMediafile(context.Background(), 13, 3, http.Header{})
	if err != nil {
		t.Fatal(err)
	}

	if !result.OK {
		t.Error("expected OK to be true")
	}
	if result.FileID != 7 {
		t.Errorf("expected file id 7, got %d", result.FileID)
	}
	if result.Filename != "photo.jpg" {
		t.Errorf("expected filename 'photo.jpg', got %q", result.Filename)
	}
}

func TestCheckMeetingMediafileNoPermissions(t *testing.T) {
	client, _ := newTestClient(t, http.StatusOK, `{}`, nil)

	result, err := client.CheckMeetingMediafile(context.Background(), 13, 3, http.Header{})
	if err != nil {
		t.Fatal(err)
	}

	if result.OK {
		t.Error("expected OK to be false")
	}
}

func TestCheckMeetingMediafileMissingRelations(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{"missing mediafile_id", `{"meeting_mediafile/3/id": 3}`},
		{"null mediafile_id", `{"meeting_mediafile/3/id": 3, "meeting_mediafile/3/mediafile_id": null}`},
		{"missing filename", `{"meeting_mediafile/3/id": 3, "meeting_mediafile/3/mediafile_id": 7}`},
		{"empty filename", `{"meeting_mediafile/3/id": 3, "meeting_mediafile/3/mediafile_id": 7, "mediafile/7/filename": ""}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, _ := newTestClient(t, http.StatusOK, tt.body, nil)

			if _, err := client.CheckMeetingMediafile(context.Background(), 13, 3, http.Header{}); err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestFilterHeaders(t *testing.T) {
	headers := http.Header{}
	headers.Set("Cookie", "refreshId=token")
	headers.Set("Content-Length", "42")
	headers.Set("Content-Type", "text/plain")
	headers.Set("X-Custom", "value")

	filtered := filterHeaders(headers)

	if filtered.Get("Cookie") != "refreshId=token" {
		t.Errorf("expected the cookie to be kept, got %q", filtered.Get("Cookie"))
	}
	if filtered.Get("X-Custom") != "value" {
		t.Errorf("expected the custom header to be kept, got %q", filtered.Get("X-Custom"))
	}
	if filtered.Get("Content-Length") != "" {
		t.Error("expected content-length to be filtered out")
	}
	if filtered.Get("Content-Type") != "" {
		t.Error("expected content-type to be filtered out")
	}
	if filtered.Get("Host") != "" {
		t.Error("expected host to be filtered out")
	}
}
