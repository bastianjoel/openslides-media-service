// Package autoupdate is a client for the openslides-autoupdate-service.
package autoupdate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

const (
	checkPath = "/internal/autoupdate"

	authenticationHeader = "Authentication"
)

// Client is a client for the autoupdate service.
type Client struct {
	url    string
	client *http.Client
}

// NewClient creates a new client for the autoupdate service.
func NewClient(host string, port int) *Client {
	return &Client{
		url:    fmt.Sprintf("http://%s:%d%s", host, port, checkPath),
		client: &http.Client{Timeout: 30 * time.Second},
	}
}

// Result is the result of a permission check.
type Result struct {
	// OK is false, if the object does not exist or the user has no
	// permissions to see it.
	OK bool

	// FileID is the global mediafile id. It is only set for requests to
	// CheckMeetingMediafile.
	FileID int

	// Filename is the filename of the mediafile.
	Filename string

	// Authentication is the Authentication header of the autoupdate
	// response. It has to be added to the response of the media service.
	Authentication string
}

type checkRequest struct {
	Collection string         `json:"collection"`
	Fields     map[string]any `json:"fields"`
	IDs        []int          `json:"ids"`
}

// CheckFileID checks, if the user has the permission to see the mediafile with
// the given id, and returns its filename.
func (c *Client) CheckFileID(ctx context.Context, userID, fileID int, headers http.Header) (Result, error) {
	payload := []checkRequest{
		{
			Collection: "mediafile",
			Fields: map[string]any{
				"id":       nil,
				"filename": nil,
			},
			IDs: []int{fileID},
		},
	}

	content, authentication, err := c.check(ctx, userID, payload, headers)
	if err != nil {
		return Result{}, err
	}

	result := Result{
		OK:             idMatches(content, fmt.Sprintf("mediafile/%d/id", fileID), fileID),
		Authentication: authentication,
	}
	if !result.OK {
		return result, nil
	}

	filename, ok := content[fmt.Sprintf("mediafile/%d/filename", fileID)]
	if !ok {
		return Result{}, fmt.Errorf("the autoupdate did not provide a filename")
	}

	result.Filename = valueToString(filename)
	return result, nil
}

// CheckMeetingMediafile checks, if the user has the permission to see the
// meeting mediafile with the given id, and returns the global mediafile id and
// the filename.
func (c *Client) CheckMeetingMediafile(ctx context.Context, userID, meetingMediafileID int, headers http.Header) (Result, error) {
	payload := []checkRequest{
		{
			Collection: "meeting_mediafile",
			Fields: map[string]any{
				"id": nil,
				"mediafile_id": map[string]any{
					"type":       "relation",
					"collection": "mediafile",
					"fields": map[string]any{
						"id":       nil,
						"filename": nil,
					},
				},
			},
			IDs: []int{meetingMediafileID},
		},
	}

	content, authentication, err := c.check(ctx, userID, payload, headers)
	if err != nil {
		return Result{}, err
	}

	mmfPrefix := fmt.Sprintf("meeting_mediafile/%d", meetingMediafileID)

	result := Result{
		OK:             idMatches(content, mmfPrefix+"/id", meetingMediafileID),
		Authentication: authentication,
	}
	if !result.OK {
		return result, nil
	}

	value, ok := content[mmfPrefix+"/mediafile_id"]
	if !ok || value == nil {
		return Result{}, fmt.Errorf("the autoupdate did not provide a mediafile_id")
	}

	number, ok := value.(json.Number)
	if !ok {
		return Result{}, fmt.Errorf("the autoupdate did not provide a mediafile_id")
	}

	fileID, err := number.Int64()
	if err != nil || fileID == 0 {
		return Result{}, fmt.Errorf("the autoupdate did not provide a mediafile_id")
	}
	result.FileID = int(fileID)

	filename, ok := content[fmt.Sprintf("mediafile/%d/filename", fileID)]
	if !ok || filename == nil || filename == "" {
		return Result{}, fmt.Errorf("the autoupdate did not provide a filename")
	}

	result.Filename = valueToString(filename)
	return result, nil
}

func (c *Client) check(ctx context.Context, userID int, payload []checkRequest, headers http.Header) (map[string]any, string, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, "", fmt.Errorf("marshal payload: %w", err)
	}

	requestURL := fmt.Sprintf("%s?user_id=%d&single=1", c.url, userID)

	req, err := http.NewRequestWithContext(ctx, "POST", requestURL, bytes.NewReader(body))
	if err != nil {
		return nil, "", fmt.Errorf("create request: %w", err)
	}

	req.Header = filterHeaders(headers)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("the server didn't respond: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	authentication := resp.Header.Get(authenticationHeader)

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("the server responded with an unexpected code %d: %s", resp.StatusCode, string(respBody))
	}

	decoder := json.NewDecoder(bytes.NewReader(respBody))
	decoder.UseNumber()

	var content any
	if err := decoder.Decode(&content); err != nil {
		return nil, "", fmt.Errorf("the response does not contain valid json")
	}

	contentMap, ok := content.(map[string]any)
	if !ok {
		return nil, "", fmt.Errorf("the returned content is not a dict")
	}

	return contentMap, authentication, nil
}

func filterHeaders(headers http.Header) http.Header {
	filtered := http.Header{}
	for key, values := range headers {
		lowerKey := strings.ToLower(key)
		if lowerKey == "host" || strings.HasPrefix(lowerKey, "content") {
			continue
		}
		filtered[key] = slices.Clone(values)
	}
	return filtered
}

func idMatches(content map[string]any, key string, id int) bool {
	value, ok := content[key]
	if !ok {
		return false
	}

	number, ok := value.(json.Number)
	if !ok {
		return false
	}

	numberValue, err := number.Float64()
	if err != nil {
		return false
	}

	return numberValue == float64(id)
}

func valueToString(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	case nil:
		return ""
	default:
		return fmt.Sprintf("%v", v)
	}
}
