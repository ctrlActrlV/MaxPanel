package main

import (
	"bytes"
	"encoding/json"
	"github.com/max-panel/max-panel/internal/auth"
	"github.com/max-panel/max-panel/internal/metrics"
	"github.com/max-panel/max-panel/internal/store"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAccountLifecycle(t *testing.T) {
	dir := t.TempDir() + "/private"
	db, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := server{store: db, sessions: auth.NewSessionManager(), limiter: auth.NewRateLimiter(10, 5*time.Minute), collector: metrics.NewCollector()}
	routes := s.routes()
	var cookie *http.Cookie
	call := func(want int, method, path string, body any, header bool) *httptest.ResponseRecorder {
		t.Helper()
		data, _ := json.Marshal(body)
		req := httptest.NewRequest(method, "https://localhost/api/"+path, bytes.NewReader(data))
		if header {
			req.Header.Set("X-Requested-With", "maxpanel")
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		res := httptest.NewRecorder()
		routes.ServeHTTP(res, req)
		if res.Code != want {
			t.Fatalf("%s %s: expected %d, got %d", method, path, want, res.Code)
		}
		if res.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("response may be cached")
		}
		return res
	}
	call(401, "GET", "metrics", nil, true)
	call(403, "POST", "setup", nil, false)
	req := httptest.NewRequest("POST", "https://localhost/api/setup", nil)
	req.Header.Set("Origin", "https://different.invalid")
	req.Header.Set("X-Requested-With", "maxpanel")
	res := httptest.NewRecorder()
	routes.ServeHTTP(res, req)
	if res.Code != 403 {
		t.Fatal("expected origin check")
	}
	token, err := store.ReadToken(dir)
	if err != nil || token == "" {
		t.Fatal("missing token")
	}
	status := call(200, "GET", "status", nil, false)
	if bytes.Contains(status.Body.Bytes(), []byte(token)) {
		t.Fatal("setup token exposed")
	}
	credentials := map[string]string{"username": "manager", "password": "a synthetic password"}
	call(403, "POST", "setup", credentials, true)
	credentials["token"] = token
	setup := call(201, "POST", "setup", credentials, true)
	cookie = setup.Result().Cookies()[0]
	if cookie.Name != "__Host-maxpanel_session" || cookie.Path != "/" || cookie.Domain != "" || !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("cookie settings")
	}
	if value, _ := store.ReadToken(dir); value != "" {
		t.Fatal("token not consumed")
	}
	call(409, "POST", "setup", credentials, true)
	for _, path := range []string{"metrics", "audit", "processes"} {
		call(200, "GET", path, nil, true)
	}
	call(403, "POST", "logout", nil, false)
	call(403, "POST", "security/totp/init", map[string]string{"password": "incorrect"}, true)
	call(200, "POST", "security/totp/init", map[string]string{"password": credentials["password"]}, true)
	if db.GetAdmin().TOTPSecret != "" {
		t.Fatal("pending enrollment stored")
	}
	call(400, "POST", "security/totp/enable", map[string]string{"code": "bad"}, true)
	other, err := s.sessions.Create("manager")
	if err != nil {
		t.Fatal(err)
	}
	call(200, "POST", "security/password", map[string]string{"current_password": credentials["password"], "new_password": "another test password"}, true)
	if _, valid := s.sessions.Validate(other.Token); valid {
		t.Fatal("other session still valid")
	}
	call(401, "GET", "metrics", nil, true)
	delete(credentials, "token")
	call(401, "POST", "login", credentials, true)
	credentials["password"] = "another test password"
	cookie = call(200, "POST", "login", credentials, true).Result().Cookies()[0]
	admin := db.GetAdmin()
	admin.TOTPEnabled = true
	admin.TOTPSecret, err = auth.GenerateTOTPSecret()
	if err != nil || db.SaveAdmin(*admin) != nil {
		t.Fatal("fixture failed")
	}
	call(409, "POST", "security/totp/init", map[string]string{"password": credentials["password"]}, true)
	call(403, "POST", "security/totp/disable", map[string]string{"password": credentials["password"]}, true)
	if !db.GetAdmin().TOTPEnabled {
		t.Fatal("active factor lost")
	}
	call(200, "POST", "logout", nil, true)
	call(401, "GET", "audit", nil, true)
	public := call(200, "GET", "status", nil, false)
	if bytes.Contains(public.Body.Bytes(), []byte("totp_enabled")) || bytes.Contains(public.Body.Bytes(), []byte("manager")) {
		t.Fatal("account details exposed before login")
	}
	for _, path := range []string{"hosting", "hosting/details", "hosting/files", "hosting/archive", "hosting/export", "hosting/logs", "services", "services/logs", "firewall"} {
		call(401, "GET", path, nil, true)
	}
	for _, path := range []string{"hosting", "hosting/files", "hosting/import", "hosting/credentials", "security/password", "services/action", "firewall/toggle"} {
		call(401, "POST", path, nil, true)
	}
	call(401, "POST", "login", credentials, true)
}
func TestStrictJSON(t *testing.T) {
	for _, data := range []string{"{} {}", "{\"other\":1}", "{", "null []"} {
		r := httptest.NewRequest("POST", "/", bytes.NewBufferString(data))
		if decodeJSON(r, &struct{}{}) == nil {
			t.Error("unexpected JSON accepted")
		}
	}
}
