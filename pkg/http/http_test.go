package http_test

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/OpenSlides/openslides-go/datastore/pgtest"
	"github.com/OpenSlides/openslides-go/environment"
	"github.com/OpenSlides/openslides-media-service/pkg/auth"
	"github.com/OpenSlides/openslides-media-service/pkg/database"
	mediaHttp "github.com/OpenSlides/openslides-media-service/pkg/http"
	"github.com/golang-jwt/jwt/v4"
)

func base64Encode(s string) string {
	return base64.StdEncoding.EncodeToString([]byte(s))
}

func TestMain(m *testing.M) {
	os.Exit(pgtest.RunTests(m))
}

var (
	pgOnce sync.Once
	pg     *pgtest.PostgresTest
	pgErr  error
)

func getPostgres(t *testing.T) *pgtest.PostgresTest {
	t.Helper()

	pgOnce.Do(func() {
		pg, pgErr = pgtest.NewPostgresTest(t)
	})
	if pgErr != nil {
		t.Fatal(pgErr)
	}

	return pg
}

type testService struct {
	server     *httptest.Server
	autoupdate *fakeAutoupdate
}

// newTestService creates a full media service with a fake autoupdate service
// and a fresh database. The database is reset to the test data (ids 2, 3, 21
// and 22) for every call.
func newTestService(t *testing.T, devMode bool) *testService {
	t.Helper()

	ctx := t.Context()

	pg := getPostgres(t)

	port, err := strconv.Atoi(pg.Env["DATABASE_PORT"])
	if err != nil {
		t.Fatal(err)
	}

	db, err := database.New(ctx, "localhost", port, pg.Env["DATABASE_NAME"], pg.Env["DATABASE_USER"], "openslides")
	if err != nil {
		t.Fatal(err)
	}

	conn, err := pg.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()

	if _, err := conn.Exec(ctx, "TRUNCATE media.mediafile_data"); err != nil {
		t.Fatal(err)
	}

	seedData := []struct {
		id       int
		mimetype string
		data     []byte
	}{
		{2, "text/plain", []byte("a2")},
		{3, "image/jpeg", []byte{0xff, 0xd8, 0xff}},
		{21, "text/plain", []byte("f21")},
		{22, "text/plain", []byte("f22")},
	}
	for _, seed := range seedData {
		if _, err := conn.Exec(ctx, `INSERT INTO media.mediafile_data (id, mimetype, data) VALUES ($1, $2, $3)`, seed.id, seed.mimetype, seed.data); err != nil {
			t.Fatal(err)
		}
	}

	cachingDB := database.NewCachingDatabase(db, 20)
	t.Cleanup(cachingDB.Close)

	autoupdate := newFakeAutoupdate(t)

	lookup := new(environment.ForTests)
	authService, err := auth.New(lookup, nil)
	if err != nil {
		t.Fatal(err)
	}

	serverMux := http.NewServeMux()
	mediaHttp.New(mediaHttp.Config{
		AutoUpdateHost:      autoupdate.host,
		AutoUpdatePort:      autoupdate.port,
		ClientCacheDuration: 86400,
		DevMode:             devMode,
	}, serverMux, cachingDB, authService)

	server := httptest.NewServer(serverMux)
	t.Cleanup(server.Close)

	return &testService{server: server, autoupdate: autoupdate}
}

func (s *testService) get(t *testing.T, path string, cookie *http.Cookie, headers map[string]string) *http.Response {
	t.Helper()

	req, err := http.NewRequest("GET", s.server.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}

	return s.do(t, req)
}

func (s *testService) post(t *testing.T, path string, body any) *http.Response {
	t.Helper()

	jsonBody, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}

	req, err := http.NewRequest("POST", s.server.URL+path, strings.NewReader(string(jsonBody)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")

	return s.do(t, req)
}

func (s *testService) postRaw(t *testing.T, path string, body string) *http.Response {
	t.Helper()

	req, err := http.NewRequest("POST", s.server.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")

	return s.do(t, req)
}

func (s *testService) do(t *testing.T, req *http.Request) *http.Response {
	t.Helper()

	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	return resp
}

// validCookie creates an auth cookie signed with the development cookie key.
func validCookie(t *testing.T, userID int) *http.Cookie {
	t.Helper()

	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"userId":    userID,
		"sessionId": "test-session",
	}).SignedString([]byte(auth.DebugCookieKey))
	if err != nil {
		t.Fatal(err)
	}

	return &http.Cookie{Name: "refreshId", Value: "bearer%20" + token}
}

func checkErrorMessage(t *testing.T, resp *http.Response) {
	t.Helper()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}

	var payload map[string]string
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("response is no json: %s", body)
	}

	message, ok := payload["message"]
	if !ok {
		t.Fatalf("response does not contain a message: %s", body)
	}

	if !strings.HasPrefix(message, "Media-Server: ") {
		t.Errorf("expected message with prefix 'Media-Server: ', got %q", message)
	}
}

func TestHealth(t *testing.T) {
	service := newTestService(t, true)

	resp := service.get(t, "/system/media/health", nil, nil)
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 200 {
		t.Errorf("expected status 200, got %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}

	if string(body) != `{"healthy": true, "service":"media"}` {
		t.Errorf("unexpected body: %s", body)
	}
}

func TestGetPositive(t *testing.T) {
	service := newTestService(t, true)

	resp := service.get(t, "/system/media/get/2", validCookie(t, 1), nil)
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 200 {
		t.Fatalf("expected status 200, got %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "a2" {
		t.Errorf("expected body 'a2', got %q", body)
	}

	if !strings.Contains(resp.Header.Get("Content-Type"), "text/plain") {
		t.Errorf("expected content type text/plain, got %q", resp.Header.Get("Content-Type"))
	}

	if resp.Header.Get("Content-Disposition") != `attachment; filename="A.txt"` {
		t.Errorf("unexpected content disposition: %q", resp.Header.Get("Content-Disposition"))
	}

	if resp.Header.Get("Authentication") != "test-token" {
		t.Errorf("expected the authentication header to be forwarded, got %q", resp.Header.Get("Authentication"))
	}

	// The autoupdate service must be asked for user 1 with the right payload.
	if service.autoupdate.lastUserID != "1" {
		t.Errorf("expected user_id 1, got %q", service.autoupdate.lastUserID)
	}
	payload := string(service.autoupdate.lastPayload)
	if !strings.Contains(payload, `"collection":"mediafile"`) || !strings.Contains(payload, `"ids":[2]`) {
		t.Errorf("unexpected autoupdate payload: %s", payload)
	}
}

func TestGetForwardsHeaders(t *testing.T) {
	service := newTestService(t, true)

	resp := service.get(t, "/system/media/get/2", validCookie(t, 1), map[string]string{
		"X-Test-Header": "test-value",
	})
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 200 {
		t.Fatalf("expected status 200, got %d", resp.StatusCode)
	}

	if service.autoupdate.lastHeaders.Get("X-Test-Header") != "test-value" {
		t.Errorf("expected the test header to be forwarded, got %q", service.autoupdate.lastHeaders.Get("X-Test-Header"))
	}
	if service.autoupdate.lastHeaders.Get("Content-Type") != "application/json" {
		t.Errorf("expected content type application/json, got %q", service.autoupdate.lastHeaders.Get("Content-Type"))
	}
}

func TestGetAnonymous(t *testing.T) {
	// Without a cookie, the request is handled as public access (user 0).
	service := newTestService(t, true)

	resp := service.get(t, "/system/media/get/2", nil, nil)
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 200 {
		t.Fatalf("expected status 200, got %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "a2" {
		t.Errorf("expected body 'a2', got %q", body)
	}

	if service.autoupdate.lastUserID != "0" {
		t.Errorf("expected user_id 0, got %q", service.autoupdate.lastUserID)
	}
}

func TestGetInvalidCookieRedirects(t *testing.T) {
	service := newTestService(t, true)

	resp := service.get(t, "/system/media/get/2", &http.Cookie{Name: "refreshId", Value: "bearer%20XXX"}, nil)
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 302 {
		t.Fatalf("expected status 302, got %d", resp.StatusCode)
	}
	if location := resp.Header.Get("Location"); location != "/" {
		t.Errorf("expected redirect to /, got %q", location)
	}
}

func TestGetNotFound(t *testing.T) {
	// The autoupdate service knows the file, but the database does not.
	service := newTestService(t, true)

	resp := service.get(t, "/system/media/get/1", validCookie(t, 1), nil)
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 404 {
		t.Fatalf("expected status 404, got %d", resp.StatusCode)
	}
	checkErrorMessage(t, resp)
}

func TestGetInvalidAutoupdateResponses(t *testing.T) {
	service := newTestService(t, true)

	for _, id := range []int{10, 11, 12, 13, 14} {
		resp := service.get(t, fmt.Sprintf("/system/media/get/%d", id), validCookie(t, 1), nil)
		if resp.StatusCode != 500 {
			t.Errorf("id %d: expected status 500, got %d", id, resp.StatusCode)
		} else {
			checkErrorMessage(t, resp)
		}
		_ = resp.Body.Close()
	}
}

func TestGetNoPermissions(t *testing.T) {
	service := newTestService(t, true)

	resp := service.get(t, "/system/media/get/20", validCookie(t, 1), nil)
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 404 {
		t.Fatalf("expected status 404, got %d", resp.StatusCode)
	}
	checkErrorMessage(t, resp)
}

func TestGetInvalidPathID(t *testing.T) {
	service := newTestService(t, true)

	resp := service.get(t, "/system/media/get/abc", validCookie(t, 1), nil)
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 404 {
		t.Fatalf("expected status 404, got %d", resp.StatusCode)
	}
}

func TestGetCacheControl(t *testing.T) {
	service := newTestService(t, false)

	resp := service.get(t, "/system/media/get/2", validCookie(t, 1), nil)
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 200 {
		t.Fatalf("expected status 200, got %d", resp.StatusCode)
	}

	if cacheControl := resp.Header.Get("Cache-Control"); cacheControl != "private, max-age=86400" {
		t.Errorf("expected Cache-Control 'private, max-age=86400', got %q", cacheControl)
	}

	// In dev mode the Cache-Control header must be skipped.
	devService := newTestService(t, true)

	resp = devService.get(t, "/system/media/get/2", validCookie(t, 1), nil)
	defer func() { _ = resp.Body.Close() }()

	if cacheControl := resp.Header.Get("Cache-Control"); cacheControl != "" {
		t.Errorf("expected no Cache-Control header in dev mode, got %q", cacheControl)
	}
}

func TestGetFilenameEncoding(t *testing.T) {
	service := newTestService(t, true)

	tests := []struct {
		id          int
		expectedPfx string
		expectedSfx string
	}{
		// ü (U+00FC) can be encoded in latin1 and is kept as single byte.
		{21, `attachment; filename="f` + string([]byte{0xFC}), `.jpg"`},
		// 日 (U+65E5) can not be encoded in latin1 and is replaced with '?'.
		{22, `attachment; filename="?`, `test"`},
	}

	for _, tt := range tests {
		resp := service.get(t, fmt.Sprintf("/system/media/get/%d", tt.id), validCookie(t, 1), nil)
		if resp.StatusCode != 200 {
			t.Fatalf("id %d: expected status 200, got %d", tt.id, resp.StatusCode)
		}
		_ = resp.Body.Close()

		header := resp.Header.Get("Content-Disposition")
		if !strings.HasPrefix(header, tt.expectedPfx) || !strings.HasSuffix(header, tt.expectedSfx) || header != tt.expectedPfx+tt.expectedSfx {
			t.Errorf("id %d: unexpected content disposition %q", tt.id, header)
		}
	}
}

func TestGetMeeting(t *testing.T) {
	service := newTestService(t, true)

	resp := service.get(t, "/system/media/get-meeting/100", validCookie(t, 1), nil)
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 200 {
		t.Fatalf("expected status 200, got %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "a2" {
		t.Errorf("expected body 'a2', got %q", body)
	}

	if resp.Header.Get("Content-Disposition") != `attachment; filename="A.txt"` {
		t.Errorf("unexpected content disposition: %q", resp.Header.Get("Content-Disposition"))
	}

	payload := string(service.autoupdate.lastPayload)
	if !strings.Contains(payload, `"collection":"meeting_mediafile"`) || !strings.Contains(payload, `"mediafile_id"`) {
		t.Errorf("unexpected autoupdate payload: %s", payload)
	}
}

func TestGetMeetingNotFound(t *testing.T) {
	service := newTestService(t, true)

	resp := service.get(t, "/system/media/get-meeting/101", validCookie(t, 1), nil)
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 404 {
		t.Fatalf("expected status 404, got %d", resp.StatusCode)
	}
	checkErrorMessage(t, resp)
}

func TestGetMeetingIdMismatch(t *testing.T) {
	service := newTestService(t, true)

	resp := service.get(t, "/system/media/get-meeting/105", validCookie(t, 1), nil)
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 404 {
		t.Fatalf("expected status 404, got %d", resp.StatusCode)
	}
}

func TestGetMeetingInvalidResponses(t *testing.T) {
	service := newTestService(t, true)

	// 102: no mediafile_id, 103: mediafile_id 0, 104: no filename, 106: no dict.
	for _, id := range []int{102, 103, 104, 106} {
		resp := service.get(t, fmt.Sprintf("/system/media/get-meeting/%d", id), validCookie(t, 1), nil)
		if resp.StatusCode != 500 {
			t.Errorf("id %d: expected status 500, got %d", id, resp.StatusCode)
		} else {
			checkErrorMessage(t, resp)
		}
		_ = resp.Body.Close()
	}
}

func TestUploadGood(t *testing.T) {
	service := newTestService(t, true)

	payload := map[string]any{
		"file":     base64Encode("testtesttest"),
		"id":       4,
		"mimetype": "text/plain",
	}

	resp := service.post(t, "/internal/media/upload_mediafile/", payload)
	_ = resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("expected status 200, got %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) != 0 {
		t.Errorf("expected empty body, got %q", body)
	}

	getResp := service.get(t, "/system/media/get/4", validCookie(t, 1), nil)
	defer func() { _ = getResp.Body.Close() }()

	if getResp.StatusCode != 200 {
		t.Fatalf("expected status 200, got %d", getResp.StatusCode)
	}

	body, err = io.ReadAll(getResp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "testtesttest" {
		t.Errorf("expected body 'testtesttest', got %q", body)
	}
}

func TestUploadTwice(t *testing.T) {
	service := newTestService(t, true)

	payload := map[string]any{
		"file":     base64Encode("testtesttest"),
		"id":       4,
		"mimetype": "text/plain",
	}

	resp := service.post(t, "/internal/media/upload_mediafile/", payload)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("expected status 200, got %d", resp.StatusCode)
	}

	resp = service.post(t, "/internal/media/upload_mediafile/", payload)
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 500 {
		t.Fatalf("expected status 500, got %d", resp.StatusCode)
	}
	checkErrorMessage(t, resp)
}

func TestUploadNotBase64(t *testing.T) {
	service := newTestService(t, true)

	payload := map[string]any{
		"file":     "XXX",
		"id":       4,
		"mimetype": "text/plain",
	}

	resp := service.post(t, "/internal/media/upload_mediafile/", payload)
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 400 {
		t.Fatalf("expected status 400, got %d", resp.StatusCode)
	}
	checkErrorMessage(t, resp)
}

func TestUploadBrokenID(t *testing.T) {
	service := newTestService(t, true)

	payload := map[string]any{
		"file":     base64Encode("testtesttest"),
		"id":       "XXX",
		"mimetype": "text/plain",
	}

	resp := service.post(t, "/internal/media/upload_mediafile/", payload)
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 400 {
		t.Fatalf("expected status 400, got %d", resp.StatusCode)
	}
	checkErrorMessage(t, resp)
}

func TestUploadMissingMimetype(t *testing.T) {
	service := newTestService(t, true)

	payload := map[string]any{
		"file": base64Encode("testtesttest"),
		"id":   6,
	}

	resp := service.post(t, "/internal/media/upload_mediafile/", payload)
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 400 {
		t.Fatalf("expected status 400, got %d", resp.StatusCode)
	}
	checkErrorMessage(t, resp)
}

func TestUploadMissingID(t *testing.T) {
	service := newTestService(t, true)

	payload := map[string]any{
		"file":     base64Encode("testtesttest"),
		"mimetype": "text/plain",
	}

	resp := service.post(t, "/internal/media/upload_mediafile/", payload)
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 400 {
		t.Fatalf("expected status 400, got %d", resp.StatusCode)
	}
	checkErrorMessage(t, resp)
}

func TestUploadFloatIDIsTruncated(t *testing.T) {
	service := newTestService(t, true)

	payload := map[string]any{
		"file":     base64Encode("testtesttest"),
		"id":       7.9,
		"mimetype": "text/plain",
	}

	resp := service.post(t, "/internal/media/upload_mediafile/", payload)
	_ = resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("expected status 200, got %d", resp.StatusCode)
	}

	// Uploading id 7 again must fail, because 7.9 was truncated to 7.
	payload["id"] = 7
	resp = service.post(t, "/internal/media/upload_mediafile/", payload)
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 500 {
		t.Fatalf("expected status 500, got %d", resp.StatusCode)
	}
}

func TestUploadNotJSON(t *testing.T) {
	service := newTestService(t, true)

	resp := service.postRaw(t, "/internal/media/upload_mediafile/", "some text")
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 400 {
		t.Fatalf("expected status 400, got %d", resp.StatusCode)
	}
	checkErrorMessage(t, resp)
}

func TestDuplicateGood(t *testing.T) {
	service := newTestService(t, true)

	payload := map[string]any{
		"source_id": 2,
		"target_id": 5,
	}

	resp := service.post(t, "/internal/media/duplicate_mediafile/", payload)
	_ = resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("expected status 200, got %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) != 0 {
		t.Errorf("expected empty body, got %q", body)
	}

	getResp := service.get(t, "/system/media/get/5", validCookie(t, 1), nil)
	defer func() { _ = getResp.Body.Close() }()

	if getResp.StatusCode != 200 {
		t.Fatalf("expected status 200, got %d", getResp.StatusCode)
	}

	body, err = io.ReadAll(getResp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "a2" {
		t.Errorf("expected body 'a2', got %q", body)
	}
	if !strings.Contains(getResp.Header.Get("Content-Type"), "text/plain") {
		t.Errorf("expected content type text/plain, got %q", getResp.Header.Get("Content-Type"))
	}
}

func TestDuplicateBrokenSource(t *testing.T) {
	service := newTestService(t, true)

	payload := map[string]any{
		"source_id": 4,
		"target_id": 6,
	}

	resp := service.post(t, "/internal/media/duplicate_mediafile/", payload)
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 404 {
		t.Fatalf("expected status 404, got %d", resp.StatusCode)
	}
	checkErrorMessage(t, resp)
}

func TestDuplicateBrokenTarget(t *testing.T) {
	service := newTestService(t, true)

	payload := map[string]any{
		"source_id": 2,
		"target_id": 3,
	}

	resp := service.post(t, "/internal/media/duplicate_mediafile/", payload)
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 500 {
		t.Fatalf("expected status 500, got %d", resp.StatusCode)
	}
	checkErrorMessage(t, resp)
}

func TestDuplicateEmpty(t *testing.T) {
	service := newTestService(t, true)

	resp := service.post(t, "/internal/media/duplicate_mediafile/", map[string]any{})
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 400 {
		t.Fatalf("expected status 400, got %d", resp.StatusCode)
	}
	checkErrorMessage(t, resp)
}

func TestDuplicateNotJSON(t *testing.T) {
	service := newTestService(t, true)

	resp := service.postRaw(t, "/internal/media/duplicate_mediafile/", "some text")
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 400 {
		t.Fatalf("expected status 400, got %d", resp.StatusCode)
	}
	checkErrorMessage(t, resp)
}

func TestDeleteGood(t *testing.T) {
	service := newTestService(t, true)

	// Fill the cache with mediafile 2.
	getResp := service.get(t, "/system/media/get/2", validCookie(t, 1), nil)
	_ = getResp.Body.Close()
	if getResp.StatusCode != 200 {
		t.Fatalf("expected status 200, got %d", getResp.StatusCode)
	}

	resp := service.post(t, "/internal/media/delete_mediafile/", map[string]any{"id": 2})
	_ = resp.Body.Close()

	if resp.StatusCode != 200 {
		t.Fatalf("expected status 200, got %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) != 0 {
		t.Errorf("expected empty body, got %q", body)
	}

	// The mediafile and its data are gone. The autoupdate service still
	// knows the file, but the database does not.
	getResp = service.get(t, "/system/media/get/2", validCookie(t, 1), nil)
	defer func() { _ = getResp.Body.Close() }()

	if getResp.StatusCode != 404 {
		t.Fatalf("expected status 404, got %d", getResp.StatusCode)
	}
	checkErrorMessage(t, getResp)
}

func TestDeleteNotExisting(t *testing.T) {
	// Deleting a mediafile that does not exist is not an error, so the
	// backend can delete whole id trees without checking each file.
	service := newTestService(t, true)

	resp := service.post(t, "/internal/media/delete_mediafile/", map[string]any{"id": 99})
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 200 {
		t.Fatalf("expected status 200, got %d", resp.StatusCode)
	}
}

func TestDeleteMissingID(t *testing.T) {
	service := newTestService(t, true)

	resp := service.post(t, "/internal/media/delete_mediafile/", map[string]any{})
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 400 {
		t.Fatalf("expected status 400, got %d", resp.StatusCode)
	}
	checkErrorMessage(t, resp)
}

func TestDeleteBrokenID(t *testing.T) {
	service := newTestService(t, true)

	resp := service.post(t, "/internal/media/delete_mediafile/", map[string]any{"id": "XXX"})
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 400 {
		t.Fatalf("expected status 400, got %d", resp.StatusCode)
	}
	checkErrorMessage(t, resp)
}

func TestDeleteNotJSON(t *testing.T) {
	service := newTestService(t, true)

	resp := service.postRaw(t, "/internal/media/delete_mediafile/", "some text")
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != 400 {
		t.Fatalf("expected status 400, got %d", resp.StatusCode)
	}
	checkErrorMessage(t, resp)
}

// fakeAutoupdate is a fake for the autoupdate service. It reimplements the
// behavior of the Python test dummy.
type fakeAutoupdate struct {
	server *httptest.Server
	host   string
	port   int

	mu          sync.Mutex
	lastUserID  string
	lastPayload []byte
	lastHeaders http.Header
}

func newFakeAutoupdate(t *testing.T) *fakeAutoupdate {
	t.Helper()

	fake := &fakeAutoupdate{}
	fake.server = httptest.NewServer(fake)
	t.Cleanup(fake.server.Close)

	parsedURL, err := url.Parse(fake.server.URL)
	if err != nil {
		t.Fatal(err)
	}

	fake.host = parsedURL.Hostname()
	port, err := strconv.Atoi(parsedURL.Port())
	if err != nil {
		t.Fatal(err)
	}
	fake.port = port

	return fake
}

type fakeCheckRequest struct {
	Collection string          `json:"collection"`
	Fields     json.RawMessage `json:"fields"`
	IDs        []int           `json:"ids"`
}

func (f *fakeAutoupdate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/internal/autoupdate" {
		http.NotFound(w, r)
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "read body", 500)
		return
	}

	var payload []fakeCheckRequest
	if err := json.Unmarshal(body, &payload); err != nil || len(payload) != 1 || len(payload[0].IDs) != 1 {
		http.Error(w, "invalid payload", 400)
		return
	}

	f.mu.Lock()
	f.lastUserID = r.URL.Query().Get("user_id")
	f.lastPayload = body
	f.lastHeaders = r.Header.Clone()
	f.mu.Unlock()

	id := payload[0].IDs[0]

	if payload[0].Collection == "meeting_mediafile" {
		f.handleMeetingMediafile(w, id)
		return
	}

	f.handleMediafile(w, id)
}

func (f *fakeAutoupdate) handleMediafile(w http.ResponseWriter, id int) {
	switch id {
	case 1:
		// Valid response from autoupdate, but not found in DB.
		f.writeJSON(w, map[string]any{
			"mediafile/1/id":       1,
			"mediafile/1/filename": "Does not exist",
		})
	case 2:
		f.writeAuthJSON(w, map[string]any{
			"mediafile/2/id":       2,
			"mediafile/2/filename": "A.txt",
		})
	case 3:
		f.writeJSON(w, map[string]any{
			"mediafile/3/id":       3,
			"mediafile/3/filename": "in.jpg",
		})
	case 4, 5, 6, 7:
		// OK-cases for uploaded data.
		f.writeJSON(w, map[string]any{
			fmt.Sprintf("mediafile/%d/id", id):       id,
			fmt.Sprintf("mediafile/%d/filename", id): strconv.Itoa(id),
		})
	case 21:
		f.writeJSON(w, map[string]any{
			"mediafile/21/id":       21,
			"mediafile/21/filename": "fü.jpg",
		})
	case 22:
		f.writeJSON(w, map[string]any{
			"mediafile/22/id":       22,
			"mediafile/22/filename": "日test",
		})
	case 10:
		// invalid responses: json list
		_, _ = w.Write([]byte("[null]"))
	case 11:
		// invalid responses: no json
		_, _ = w.Write([]byte("some text"))
	case 12:
		// invalid responses: status code 500
		w.WriteHeader(500)
		_, _ = w.Write([]byte("An error"))
	case 13:
		// invalid responses: json list
		_, _ = w.Write([]byte("[]"))
	case 14:
		// invalid responses: no filename
		f.writeJSON(w, map[string]any{
			"mediafile/14/id": 14,
		})
	default:
		// not found or no perms
		f.writeJSON(w, map[string]any{})
	}
}

func (f *fakeAutoupdate) handleMeetingMediafile(w http.ResponseWriter, id int) {
	switch id {
	case 100:
		f.writeAuthJSON(w, map[string]any{
			"meeting_mediafile/100/id":           100,
			"meeting_mediafile/100/mediafile_id": 2,
			"mediafile/2/filename":               "A.txt",
		})
	case 102:
		// no mediafile_id
		f.writeJSON(w, map[string]any{
			"meeting_mediafile/102/id": 102,
		})
	case 103:
		// mediafile_id 0
		f.writeJSON(w, map[string]any{
			"meeting_mediafile/103/id":           103,
			"meeting_mediafile/103/mediafile_id": 0,
		})
	case 104:
		// mediafile_id 1, but no filename for mediafile 1
		f.writeJSON(w, map[string]any{
			"meeting_mediafile/104/id":           104,
			"meeting_mediafile/104/mediafile_id": 1,
		})
	case 105:
		// id mismatch
		f.writeJSON(w, map[string]any{
			"meeting_mediafile/105/id": 999,
		})
	case 106:
		// invalid response: json list
		_, _ = w.Write([]byte("[null]"))
	default:
		// not found or no perms (id 101 and everything else)
		f.writeJSON(w, map[string]any{})
	}
}

func (f *fakeAutoupdate) writeJSON(w http.ResponseWriter, content map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(content); err != nil {
		panic(err)
	}
}

func (f *fakeAutoupdate) writeAuthJSON(w http.ResponseWriter, content map[string]any) {
	w.Header().Set("Authentication", "test-token")
	f.writeJSON(w, content)
}
