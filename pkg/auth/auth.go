// Package auth authenticates requests via the auth cookie of the
// openslides-auth-service.
//
// In contrast to github.com/OpenSlides/openslides-go/auth, only the auth
// cookie is evaluated, as browsers load media files via plain <img> or <a>
// tags, which only send cookies.
package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/OpenSlides/openslides-go/environment"
	"github.com/OpenSlides/openslides-go/oserror"
	"github.com/golang-jwt/jwt/v4"
	"github.com/ostcar/topic"
)

// DebugCookieKey is a non random auth key for development.
const DebugCookieKey = "auth-dev-cookie-key"

var (
	envAuthCookieFile = environment.NewVariable("AUTH_COOKIE_KEY_FILE", "/run/secrets/auth_cookie_key", "Key to sign the JWT auth cookie.")
)

const (
	cookieName = "refreshId"
	bearerPfx  = "bearer "
)

// pruneTime defines how long a topic id will be valid. This should be higher
// then the max livetime of a token.
const pruneTime = 15 * time.Minute

// LogoutEventer tells, when a sessionID gets revoked.
//
// The method LogoutEvent has to block until there are new data. The returned
// data is a list of sessionIDs that are revoked.
type LogoutEventer interface {
	LogoutEvent(context.Context) ([]string, error)
}

// Auth authenticates requests against the auth cookie of the
// openslides-auth-service.
type Auth struct {
	cookieKey string

	loggedoutSessions *topic.Topic[string]
}

// New initializes the Auth object.
//
// Returns the initialized Auth object and a function to be called in the
// background.
func New(lookup environment.Environmenter, messageBus LogoutEventer) (*Auth, func(context.Context, func(error)), error) {
	cookieKey, err := environment.ReadSecretWithDefault(lookup, envAuthCookieFile, DebugCookieKey)
	if err != nil {
		return nil, nil, fmt.Errorf("reading auth cookie: %w", err)
	}

	a := &Auth{
		cookieKey:         cookieKey,
		loggedoutSessions: topic.New[string](),
	}

	// Make sure the topic is not empty.
	a.loggedoutSessions.Publish("")

	background := func(ctx context.Context, errorHandler func(error)) {
		go a.listenOnLogouts(ctx, messageBus, errorHandler)
		go a.pruneOldData(ctx)
	}

	return a, background, nil
}

// Authenticate returns the user id of the given request, evaluated from the
// auth cookie.
//
// Returns an error, if the cookie is invalid or the session of the cookie was
// revoked. If no cookie is present, the user id 0 is returned.
func (a *Auth) Authenticate(r *http.Request) (int, error) {
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		if errors.Is(err, http.ErrNoCookie) {
			return 0, nil
		}
		return 0, fmt.Errorf("reading auth cookie: %w", err)
	}

	if cookie.Value == "" {
		return 0, nil
	}

	payload, err := a.parseCookie(cookie.Value)
	if err != nil {
		return 0, err
	}

	_, sessionIDs := a.loggedoutSessions.ReceiveAll()
	if payload.SessionID != "" && slices.Contains(sessionIDs, payload.SessionID) {
		return 0, errors.New("session revoked")
	}

	return payload.UserID, nil
}

type cookiePayload struct {
	jwt.RegisteredClaims
	UserID    int    `json:"userId"`
	SessionID string `json:"sessionId"`
}

func (a *Auth) parseCookie(value string) (*cookiePayload, error) {
	decoded, err := url.QueryUnescape(value)
	if err != nil {
		return nil, fmt.Errorf("unescape cookie value: %w", err)
	}

	token, err := jwt.ParseWithClaims(strings.TrimPrefix(decoded, bearerPfx), &cookiePayload{}, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %s", token.Method.Alg())
		}
		return []byte(a.cookieKey), nil
	})
	if err != nil {
		return nil, fmt.Errorf("invalid auth cookie: %w", err)
	}

	return token.Claims.(*cookiePayload), nil
}

// listenOnLogouts listen on logout events and marks sessions as revoked.
func (a *Auth) listenOnLogouts(ctx context.Context, logoutEventer LogoutEventer, errHandler func(error)) {
	if errHandler == nil {
		errHandler = func(error) {}
	}

	for {
		data, err := logoutEventer.LogoutEvent(ctx)
		if err != nil {
			if oserror.ContextDone(err) {
				return
			}

			errHandler(fmt.Errorf("receiving logout event: %w", err))
			time.Sleep(time.Second)
			continue
		}

		a.loggedoutSessions.Publish(data...)
	}
}

// pruneOldData removes old logout events.
func (a *Auth) pruneOldData(ctx context.Context) {
	tick := time.NewTicker(5 * time.Minute)
	defer tick.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			a.loggedoutSessions.Prune(time.Now().Add(-pruneTime))
		}
	}
}
