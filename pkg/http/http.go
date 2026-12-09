// Package http provides the HTTP server of the media service.
package http

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/OpenSlides/openslides-media-service/pkg/auth"
	"github.com/OpenSlides/openslides-media-service/pkg/autoupdate"
	"github.com/OpenSlides/openslides-media-service/pkg/database"
	"github.com/rs/zerolog/log"
)

const (
	authenticationHeader = "Authentication"
	notFoundMessage      = "Not Found."

	// maxEchoedBodyLength is the maximum number of bytes of the request
	// body that are echoed back in an error message.
	maxEchoedBodyLength = 128

	// defaultMaxRequestBodyBytes limits the size of the request bodies of
	// the internal endpoints. It is used, if Config.MaxRequestBodyBytes is
	// not set.
	defaultMaxRequestBodyBytes int64 = 256 << 20 // 256 MiB
)

// Config holds the configuration of the HTTP server.
type Config struct {
	// AutoUpdateHost is the host of the autoupdate service.
	AutoUpdateHost string

	// AutoUpdatePort is the port of the autoupdate service.
	AutoUpdatePort int

	// ClientCacheDuration is the max-age of the Cache-Control header in
	// seconds. A value of 0 disables the Cache-Control header.
	ClientCacheDuration int

	// DevMode disables the Cache-Control header.
	DevMode bool

	// MaxRequestBodyBytes is the maximum accepted size of a request body.
	// A value of 0 or less uses defaultMaxRequestBodyBytes.
	MaxRequestBodyBytes int64
}

type mediaHTTP struct {
	serverMux  *http.ServeMux
	db         *database.CachingDatabase
	autoupdate *autoupdate.Client
	auth       *auth.Auth
	cfg        Config
}

// New registers all routes of the media service on the given ServeMux.
func New(cfg Config, serverMux *http.ServeMux, db *database.CachingDatabase, a *auth.Auth) {
	if cfg.MaxRequestBodyBytes <= 0 {
		cfg.MaxRequestBodyBytes = defaultMaxRequestBodyBytes
	}

	s := &mediaHTTP{
		serverMux:  serverMux,
		db:         db,
		autoupdate: autoupdate.NewClient(cfg.AutoUpdateHost, cfg.AutoUpdatePort),
		auth:       a,
		cfg:        cfg,
	}

	s.serverMux.HandleFunc("GET /system/media/health", s.healthHandler)
	s.serverMux.HandleFunc("GET /system/media/get/{file_id}", s.getHandler)
	s.serverMux.HandleFunc("GET /system/media/get-meeting/{meeting_mediafile_id}", s.getMeetingHandler)
	s.serverMux.HandleFunc("POST /internal/media/upload_mediafile/", s.uploadHandler)
	s.serverMux.HandleFunc("POST /internal/media/duplicate_mediafile/", s.duplicateHandler)
	s.serverMux.HandleFunc("POST /internal/media/delete_mediafile/", s.deleteHandler)
}

func (s *mediaHTTP) healthHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if _, err := w.Write([]byte(`{"healthy": true, "service":"media"}`)); err != nil {
		log.Err(err).Msg("writing response")
	}
}

// getHandler serves a mediafile with a given id.
func (s *mediaHTTP) getHandler(w http.ResponseWriter, r *http.Request) {
	fileID, err := parsePathID(r.PathValue("file_id"))
	if err != nil {
		writeError(w, http.StatusNotFound, notFoundMessage)
		return
	}

	userID, err := s.auth.Authenticate(r)
	if err != nil {
		log.Err(err).Msg("invalid auth cookie")
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}

	result, err := s.autoupdate.CheckFileID(r.Context(), userID, fileID, r.Header)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "%s", err)
		return
	}

	if !result.OK {
		writeError(w, http.StatusNotFound, notFoundMessage)
		return
	}

	s.serveMediafile(w, r, fileID, result.Filename, result.Authentication)
}

// getMeetingHandler serves a mediafile of a meeting. The meeting mediafile id
// is resolved to the global mediafile id with the help of the autoupdate
// service.
func (s *mediaHTTP) getMeetingHandler(w http.ResponseWriter, r *http.Request) {
	mmfID, err := parsePathID(r.PathValue("meeting_mediafile_id"))
	if err != nil {
		writeError(w, http.StatusNotFound, notFoundMessage)
		return
	}

	userID, err := s.auth.Authenticate(r)
	if err != nil {
		log.Err(err).Msg("invalid auth cookie")
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}

	result, err := s.autoupdate.CheckMeetingMediafile(r.Context(), userID, mmfID, r.Header)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "%s", err)
		return
	}

	if !result.OK {
		writeError(w, http.StatusNotFound, notFoundMessage)
		return
	}

	s.serveMediafile(w, r, result.FileID, result.Filename, result.Authentication)
}

// uploadHandler adds a new mediafile.
func (s *mediaHTTP) uploadHandler(w http.ResponseWriter, r *http.Request) {
	dejson, body, err := s.readJSON(w, r)
	if err != nil {
		writeJSONReadError(w, err)
		return
	}

	fileRaw, ok := dejson["file"]
	if !ok {
		writeError(w, http.StatusBadRequest, "cannot decode base64 file")
		return
	}

	var fileString string
	if err := json.Unmarshal(fileRaw, &fileString); err != nil {
		writeError(w, http.StatusBadRequest, "cannot decode base64 file")
		return
	}

	data, err := base64.StdEncoding.DecodeString(fileString)
	if err != nil {
		writeError(w, http.StatusBadRequest, "cannot decode base64 file")
		return
	}

	fileID, err := parseJSONInt(dejson["id"])
	if err != nil {
		writeBadFormatError(w, body)
		return
	}

	var mimetype string
	mimetypeRaw, ok := dejson["mimetype"]
	if !ok || json.Unmarshal(mimetypeRaw, &mimetype) != nil {
		writeBadFormatError(w, body)
		return
	}

	log.Debug().Msgf("to database %d %s", fileID, mimetype)

	if err := s.db.Set(r.Context(), fileID, mimetype, data); err != nil {
		writeError(w, http.StatusInternalServerError, "%s", err)
		return
	}

	w.WriteHeader(http.StatusOK)
}

// duplicateHandler copies a mediafile to a new id.
func (s *mediaHTTP) duplicateHandler(w http.ResponseWriter, r *http.Request) {
	dejson, body, err := s.readJSON(w, r)
	if err != nil {
		writeJSONReadError(w, err)
		return
	}

	sourceID, err := parseJSONInt(dejson["source_id"])
	if err != nil {
		writeBadFormatError(w, body)
		return
	}

	targetID, err := parseJSONInt(dejson["target_id"])
	if err != nil {
		writeBadFormatError(w, body)
		return
	}

	log.Debug().Msgf("source_id %d and target_id %d", sourceID, targetID)

	mediafile, err := s.db.Get(r.Context(), sourceID)
	if err != nil {
		if errors.Is(err, database.ErrNotFound) {
			writeError(w, http.StatusNotFound, "The mediafile with id %d could not be found.", sourceID)
		} else {
			writeError(w, http.StatusInternalServerError, "%s", err)
		}
		return
	}

	if err := s.db.Set(r.Context(), targetID, mediafile.Mimetype, mediafile.Data); err != nil {
		writeError(w, http.StatusInternalServerError, "%s", err)
		return
	}

	w.WriteHeader(http.StatusOK)
}

// deleteHandler removes a mediafile and its data. Deleting a mediafile that
// does not exist is not an error.
func (s *mediaHTTP) deleteHandler(w http.ResponseWriter, r *http.Request) {
	dejson, body, err := s.readJSON(w, r)
	if err != nil {
		writeJSONReadError(w, err)
		return
	}

	fileID, err := parseJSONInt(dejson["id"])
	if err != nil {
		writeBadFormatError(w, body)
		return
	}

	log.Debug().Msgf("delete mediafile %d", fileID)

	if err := s.db.Delete(r.Context(), fileID); err != nil {
		writeError(w, http.StatusInternalServerError, "%s", err)
		return
	}

	w.WriteHeader(http.StatusOK)
}

func (s *mediaHTTP) serveMediafile(w http.ResponseWriter, r *http.Request, fileID int, filename, authentication string) {
	log.Debug().Msgf("Filename for %d is %q", fileID, filename)

	mediafile, err := s.db.Get(r.Context(), fileID)
	if err != nil {
		if errors.Is(err, database.ErrNotFound) {
			writeError(w, http.StatusNotFound, "The mediafile with id %d could not be found.", fileID)
		} else {
			writeError(w, http.StatusInternalServerError, "%s", err)
		}
		return
	}

	mimetype := mediafile.Mimetype
	if mimetype == "" {
		mimetype = "application/octet-stream"
	}

	w.Header().Set("Content-Type", mimetype)

	// HTTP header can only be encoded using latin1. Replace every rune that
	// can not be encoded with '?'.
	w.Header().Set("Content-Disposition", `attachment; filename="`+latin1Filename(filename)+`"`)

	if s.cfg.ClientCacheDuration > 0 && !s.cfg.DevMode {
		w.Header().Set("Cache-Control", fmt.Sprintf("private, max-age=%d", s.cfg.ClientCacheDuration))
	}

	if authentication != "" {
		w.Header().Set(authenticationHeader, authentication)
	}

	// The Content-Length header is set explicitly, so large mediafiles are
	// not sent with chunked transfer encoding.
	w.Header().Set("Content-Length", strconv.Itoa(len(mediafile.Data)))
	w.WriteHeader(http.StatusOK)

	if _, err := w.Write(mediafile.Data); err != nil {
		log.Err(err).Msg("writing mediafile")
	}
}

// latin1Filename encodes a filename for use in the Content-Disposition HTTP
// header. HTTP headers can only be encoded using latin1, so every rune that
// can not be encoded is replaced with '?'. Double quotes and backslashes are
// escaped, so the result is safe to use inside a quoted string.
func latin1Filename(s string) string {
	var out strings.Builder
	out.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			out.WriteByte('\\')
			out.WriteByte(byte(r))
		case r >= 0x20 && r <= 0xFF:
			out.WriteByte(byte(r))
		default:
			out.WriteByte('?')
		}
	}
	return out.String()
}

func writeError(w http.ResponseWriter, status int, format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	log.Error().Msgf("Request resulted in %d: %s", status, message)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)

	if err := json.NewEncoder(w).Encode(map[string]string{
		"message": "Media-Server: " + message,
	}); err != nil {
		log.Err(err).Msg("writing error response")
	}
}

func writeBadFormatError(w http.ResponseWriter, body []byte) {
	echo := string(body)
	if len(echo) > maxEchoedBodyLength {
		echo = echo[:maxEchoedBodyLength] + "..."
	}
	writeError(w, http.StatusBadRequest, "The post request.data is not in right format: %s", echo)
}

// writeJSONReadError writes an error response for a failed request body read.
func writeJSONReadError(w http.ResponseWriter, err error) {
	var maxBytesErr *http.MaxBytesError
	if errors.As(err, &maxBytesErr) {
		writeError(w, http.StatusRequestEntityTooLarge, "The request body is too large")
		return
	}
	writeError(w, http.StatusBadRequest, "request.data is not json")
}

// readJSON reads the request body and unmarshals it into a JSON object.
func (s *mediaHTTP) readJSON(w http.ResponseWriter, r *http.Request) (map[string]json.RawMessage, []byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, s.cfg.MaxRequestBodyBytes)

	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, nil, fmt.Errorf("read body: %w", err)
	}

	var dejson map[string]json.RawMessage
	if err := json.Unmarshal(body, &dejson); err != nil {
		return nil, nil, fmt.Errorf("unmarshal body: %w", err)
	}

	return dejson, body, nil
}

// parsePathID parses an id from the URL path.
func parsePathID(s string) (int, error) {
	id, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("parse id %q: %w", s, err)
	}
	return id, nil
}

// parseJSONInt parses an id from a JSON value. Floats are truncated, numeric
// strings are accepted, as in Python.
func parseJSONInt(raw json.RawMessage) (int, error) {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return 0, fmt.Errorf("unmarshal id: %w", err)
	}

	switch v := value.(type) {
	case float64:
		return int(v), nil
	case string:
		id, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return 0, fmt.Errorf("parse id %q: %w", v, err)
		}
		return id, nil
	default:
		return 0, fmt.Errorf("unexpected id type %T", value)
	}
}
