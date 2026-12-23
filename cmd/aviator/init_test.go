package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"emperror.dev/errors"
	"github.com/aviator-co/aviator-cli/internal/auth"
	"github.com/aviator-co/aviator-cli/internal/config"
	"github.com/zalando/go-keyring"
)

func TestSignInIfNeeded(t *testing.T) {
	session := func(expiry time.Duration) *auth.Session {
		return &auth.Session{AccessToken: "access", RefreshToken: "refresh", Expiry: time.Now().Add(expiry)}
	}
	revoked := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":"invalid_grant"}`)
	}
	renewed := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"new","refresh_token":"new","token_type":"Bearer","expires_in":7200}`)
	}

	for name, tc := range map[string]struct {
		session       *auth.Session
		apiToken      string
		tokenEndpoint http.HandlerFunc
		offline       bool
		keychainErr   error
		noTerminal    bool
		loginErr      error
		wantLogin     bool
		wantSignedOut bool
	}{
		"nothing stored":              {wantLogin: true},
		"nothing stored, login fails": {loginErr: errors.New("denied"), wantLogin: true, wantSignedOut: true},
		"nothing stored, no terminal": {noTerminal: true, wantSignedOut: true},
		"working session":             {session: session(time.Hour)},
		"expired, renewable":          {session: session(-time.Hour), tokenEndpoint: renewed},
		"expired, revoked":            {session: session(-time.Hour), tokenEndpoint: revoked, wantLogin: true},
		"API token":                   {apiToken: "token"},
		"offline":                     {session: session(-time.Hour), offline: true},
		"unreachable keychain":        {keychainErr: errors.New("locked")},
	} {
		t.Run(name, func(t *testing.T) {
			// The refresh lock lives under the user cache directory.
			t.Setenv("HOME", t.TempDir())
			t.Setenv("XDG_CACHE_HOME", t.TempDir())
			t.Setenv("LocalAppData", t.TempDir())
			keyring.MockInit()

			server := httptest.NewServer(tc.tokenEndpoint)
			t.Cleanup(server.Close)
			previous := config.Av.Aviator
			t.Cleanup(func() { config.Av.Aviator = previous })
			config.Av.Aviator.APIHost = server.URL
			config.Av.Aviator.APIToken = tc.apiToken

			if tc.session != nil {
				tc.session.TokenURL = server.URL
				if err := auth.DefaultStore().Save(server.URL, tc.session); err != nil {
					t.Fatal(err)
				}
			}
			if tc.offline {
				server.Close()
			}
			if tc.keychainErr != nil {
				keyring.MockInitWithError(tc.keychainErr)
				t.Cleanup(keyring.MockInit)
			}

			loggedIn := false
			signedOut := signInIfNeeded(context.Background(), !tc.noTerminal, func(context.Context) error {
				loggedIn = true
				return tc.loginErr
			})
			if loggedIn != tc.wantLogin || signedOut != tc.wantSignedOut {
				t.Errorf("opened sign-in = %v, still signed out = %v; want %v, %v",
					loggedIn, signedOut, tc.wantLogin, tc.wantSignedOut)
			}
		})
	}
}
