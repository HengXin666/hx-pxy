package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/auth"
)

func TestTwoFactorSessionRouteTakesAnAPIKeyAndACode(t *testing.T) {
	testServer, authService, tokenPath := newAuthTestServer(t)
	client := testServer.Client()
	ctx := context.Background()
	rawToken, err := os.ReadFile(tokenPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := authService.Setup(ctx, strings.TrimSpace(string(rawToken)), "admin", "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	key, err := authService.CreateAPIKey(ctx, "desktop")
	if err != nil {
		t.Fatal(err)
	}
	setup, err := authService.BeginTwoFactorSetup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	code, err := auth.TOTPCode(setup.Secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := authService.EnableTwoFactor(ctx, code); err != nil {
		t.Fatal(err)
	}
	url := testServer.URL + "/api/v1/auth/2fa/session"

	anonymous := postJSON(t, client, url, map[string]string{"code": code}, nil)
	anonymous.Body.Close()
	if anonymous.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no credential = %d, want 401", anonymous.StatusCode)
	}
	browser, err := authService.Login(ctx, "127.0.0.1", "admin", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	cookie := postJSON(t, client, url, map[string]string{"code": code},
		map[string]string{"Cookie": sessionCookieName + "=" + browser.Token, "X-CSRF-Token": browser.CSRFToken})
	cookie.Body.Close()
	if cookie.StatusCode != http.StatusForbidden {
		t.Fatalf("cookie session = %d, want 403", cookie.StatusCode)
	}
	wrong := postJSON(t, client, url, map[string]string{"code": "000000"}, map[string]string{"Authorization": "Bearer " + key.Key})
	wrong.Body.Close()
	if wrong.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("wrong code = %d, want 422", wrong.StatusCode)
	}

	response := postJSON(t, client, url, map[string]string{"code": code}, map[string]string{"Authorization": "Bearer " + key.Key})
	var opened twoFactorSessionResponse
	_ = json.NewDecoder(response.Body).Decode(&opened)
	response.Body.Close()
	if response.StatusCode != http.StatusCreated || opened.Token == "" || response.Header.Get("Set-Cookie") != "" {
		t.Fatalf("open = %d %+v", response.StatusCode, opened)
	}
	request, _ := http.NewRequest(http.MethodGet, testServer.URL+"/api/v1/auth/2fa/status", nil)
	request.Header.Set("Cookie", sessionCookieName+"="+opened.Token)
	statusResponse, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var status auth.TwoFactorStatus
	_ = json.NewDecoder(statusResponse.Body).Decode(&status)
	statusResponse.Body.Close()
	if statusResponse.StatusCode != http.StatusOK || !status.Verified {
		t.Fatalf("opened session status = %d %+v, want verified", statusResponse.StatusCode, status)
	}
}
