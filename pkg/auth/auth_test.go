package auth_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/OpenSlides/openslides-go/environment"
	"github.com/OpenSlides/openslides-media-service/pkg/auth"
	"github.com/golang-jwt/jwt/v4"
)

type fakeLogoutEventer struct {
	events []string
}

func (f *fakeLogoutEventer) LogoutEvent(ctx context.Context) ([]string, error) {
	if len(f.events) > 0 {
		events := f.events
		f.events = nil
		return events, nil
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func newAuth(t *testing.T) *auth.Auth {
	t.Helper()
	lookup := new(environment.ForTests)
	a, _, err := auth.New(lookup, &fakeLogoutEventer{})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func signedToken(t *testing.T, key string, claims jwt.MapClaims) string {
	t.Helper()
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func requestWithCookie(t *testing.T, cookieValue string) *http.Request {
	t.Helper()
	r := httptest.NewRequest("GET", "/system/media/get/1", nil)
	if cookieValue != "" {
		r.AddCookie(&http.Cookie{Name: "refreshId", Value: cookieValue})
	}
	return r
}

func TestAuthenticateAnonymous(t *testing.T) {
	a := newAuth(t)

	// No cookie at all.
	userID, err := a.Authenticate(requestWithCookie(t, ""))
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	if userID != 0 {
		t.Errorf("expected user id 0, got %d", userID)
	}

	// Empty cookie value.
	r := httptest.NewRequest("GET", "/system/media/get/1", nil)
	r.AddCookie(&http.Cookie{Name: "refreshId", Value: ""})
	userID, err = a.Authenticate(r)
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	if userID != 0 {
		t.Errorf("expected user id 0, got %d", userID)
	}
}

func TestAuthenticateValidCookie(t *testing.T) {
	a := newAuth(t)

	tests := []struct {
		name  string
		value string
	}{
		{
			name:  "url encoded",
			value: "bearer%20" + signedToken(t, auth.DebugCookieKey, jwt.MapClaims{"userId": 1, "sessionId": "s1"}),
		},
		{
			name:  "not url encoded",
			value: "bearer " + signedToken(t, auth.DebugCookieKey, jwt.MapClaims{"userId": 2, "sessionId": "s2"}),
		},
		{
			name:  "without sessionId",
			value: "bearer%20" + signedToken(t, auth.DebugCookieKey, jwt.MapClaims{"userId": 3}),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			userID, err := a.Authenticate(requestWithCookie(t, tt.value))
			if err != nil {
				t.Errorf("expected no error, got %v", err)
			}
			if userID == 0 {
				t.Error("expected a user id greater than 0")
			}
		})
	}
}

func TestAuthenticateInvalidCookies(t *testing.T) {
	a := newAuth(t)

	tests := []struct {
		name  string
		value string
	}{
		{
			name:  "garbage",
			value: "bearer%20XXX",
		},
		{
			name:  "wrong key",
			value: "bearer%20" + signedToken(t, "some-other-key", jwt.MapClaims{"userId": 1}),
		},
		{
			name:  "unsigned token",
			value: "bearer%20" + unsignedToken(t, jwt.MapClaims{"userId": 1}),
		},
		{
			name:  "expired token",
			value: "bearer%20" + signedToken(t, auth.DebugCookieKey, jwt.MapClaims{"userId": 1, "exp": time.Now().Add(-time.Hour).Unix()}),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := a.Authenticate(requestWithCookie(t, tt.value)); err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestAuthenticateRevokedSession(t *testing.T) {
	logoutEventer := &fakeLogoutEventer{events: []string{"revoked-session"}}

	lookup := new(environment.ForTests)
	a, background, err := auth.New(lookup, logoutEventer)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go background(ctx, nil)

	value := "bearer%20" + signedToken(t, auth.DebugCookieKey, jwt.MapClaims{"userId": 1, "sessionId": "revoked-session"})

	// The logout event is received in a goroutine. Wait for it.
	deadline := time.Now().Add(2 * time.Second)
	for {
		_, err := a.Authenticate(requestWithCookie(t, value))
		if err != nil {
			return
		}
		if time.Now().After(deadline) {
			t.Error("expected an error for a revoked session")
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func unsignedToken(t *testing.T, claims jwt.MapClaims) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodNone, claims)
	signed, err := token.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatal(err)
	}
	return signed
}
