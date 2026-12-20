package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type testUser struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

func performRequest(t *testing.T, app http.Handler, method, target, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	return rec
}

func decodeJSON(t *testing.T, rec *httptest.ResponseRecorder, dest any) {
	t.Helper()

	if err := json.Unmarshal(rec.Body.Bytes(), dest); err != nil {
		t.Fatalf("decode JSON response %q: %v", rec.Body.String(), err)
	}
}

func TestSimpleAPI_HealthAndMiddleware(t *testing.T) {
	app := newApp()

	rec := performRequest(t, app, http.MethodGet, "/healthz", "", map[string]string{
		"Origin": "http://localhost:3000",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /healthz status = %d, want 200", rec.Code)
	}

	var health struct {
		Status string `json:"status"`
	}
	decodeJSON(t, rec, &health)
	if health.Status != "ok" {
		t.Fatalf("GET /healthz status body = %q, want ok", health.Status)
	}
	if rec.Header().Get("X-Request-ID") == "" {
		t.Fatal("GET /healthz should include an X-Request-ID response header")
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := rec.Header().Get("Content-Security-Policy"); !strings.Contains(got, "default-src 'self'") {
		t.Fatalf("Content-Security-Policy = %q, want baseline CSP", got)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:3000" {
		t.Fatalf("Access-Control-Allow-Origin = %q, want allowed origin", got)
	}

	preflight := performRequest(t, app, http.MethodOptions, "/api/v1/users", "", map[string]string{
		"Origin":                        "http://localhost:3000",
		"Access-Control-Request-Method": http.MethodPost,
	})
	if preflight.Code != http.StatusNoContent {
		t.Fatalf("OPTIONS /api/v1/users status = %d, want 204", preflight.Code)
	}
	if got := preflight.Header().Get("Access-Control-Allow-Methods"); !strings.Contains(got, http.MethodPost) {
		t.Fatalf("Access-Control-Allow-Methods = %q, want POST", got)
	}
}

func TestSimpleAPI_Validation(t *testing.T) {
	app := newApp()

	rec := performRequest(t, app, http.MethodPost, "/api/v1/users",
		`{"name":"A","email":"not-an-email"}`, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("POST invalid user status = %d, want 400; body: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/problem+json") {
		t.Fatalf("POST invalid user Content-Type = %q, want problem details", got)
	}

	var problem struct {
		Title  string `json:"title"`
		Status int    `json:"status"`
		Errors []struct {
			Field string `json:"field"`
			Tag   string `json:"tag"`
		} `json:"errors"`
	}
	decodeJSON(t, rec, &problem)
	if problem.Status != http.StatusBadRequest {
		t.Fatalf("problem status = %d, want 400", problem.Status)
	}
	if problem.Title == "" {
		t.Fatal("problem title should be set")
	}
	fields := make(map[string]bool, len(problem.Errors))
	for _, field := range problem.Errors {
		fields[field.Field] = true
	}
	if !fields["name"] || !fields["email"] {
		t.Fatalf("validation fields = %v, want name and email", fields)
	}
}

func TestSimpleAPI_CRUDFlow(t *testing.T) {
	app := newApp()

	create := performRequest(t, app, http.MethodPost, "/api/v1/users",
		`{"name":"Alice","email":"alice@example.com"}`, nil)
	if create.Code != http.StatusCreated {
		t.Fatalf("POST /api/v1/users status = %d, want 201; body: %s", create.Code, create.Body.String())
	}
	if got := create.Header().Get("Location"); got != "/api/v1/users/1" {
		t.Fatalf("POST /api/v1/users Location = %q, want /api/v1/users/1", got)
	}
	var alice testUser
	decodeJSON(t, create, &alice)
	if alice != (testUser{ID: "1", Name: "Alice", Email: "alice@example.com"}) {
		t.Fatalf("created user = %+v", alice)
	}

	get := performRequest(t, app, http.MethodGet, "/api/v1/users/1", "", nil)
	if get.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/users/1 status = %d, want 200", get.Code)
	}
	var fetched testUser
	decodeJSON(t, get, &fetched)
	if fetched != alice {
		t.Fatalf("GET /api/v1/users/1 = %+v, want %+v", fetched, alice)
	}

	bob := performRequest(t, app, http.MethodPost, "/api/v1/users",
		`{"name":"Bob","email":"bob@example.com"}`, nil)
	if bob.Code != http.StatusCreated {
		t.Fatalf("POST second user status = %d, want 201; body: %s", bob.Code, bob.Body.String())
	}

	list := performRequest(t, app, http.MethodGet, "/api/v1/users", "", nil)
	if list.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/users status = %d, want 200", list.Code)
	}
	var all struct {
		Users []testUser `json:"users"`
	}
	decodeJSON(t, list, &all)
	if len(all.Users) != 2 {
		t.Fatalf("GET /api/v1/users returned %d users, want 2", len(all.Users))
	}

	filtered := performRequest(t, app, http.MethodGet, "/api/v1/users?q=alice", "", nil)
	if filtered.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/users?q=alice status = %d, want 200", filtered.Code)
	}
	var matches struct {
		Users []testUser `json:"users"`
	}
	decodeJSON(t, filtered, &matches)
	if len(matches.Users) != 1 || matches.Users[0].ID != "1" {
		t.Fatalf("filtered users = %+v, want only Alice", matches.Users)
	}

	update := performRequest(t, app, http.MethodPut, "/api/v1/users/1",
		`{"name":"Alice Smith","email":"alice.smith@example.com"}`, nil)
	if update.Code != http.StatusOK {
		t.Fatalf("PUT /api/v1/users/1 status = %d, want 200; body: %s", update.Code, update.Body.String())
	}
	var updated testUser
	decodeJSON(t, update, &updated)
	if updated != (testUser{ID: "1", Name: "Alice Smith", Email: "alice.smith@example.com"}) {
		t.Fatalf("updated user = %+v", updated)
	}

	del := performRequest(t, app, http.MethodDelete, "/api/v1/users/1", "", nil)
	if del.Code != http.StatusNoContent {
		t.Fatalf("DELETE /api/v1/users/1 status = %d, want 204", del.Code)
	}
	if del.Body.Len() != 0 {
		t.Fatalf("DELETE /api/v1/users/1 body = %q, want empty", del.Body.String())
	}

	missing := performRequest(t, app, http.MethodGet, "/api/v1/users/1", "", nil)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("GET deleted user status = %d, want 404", missing.Code)
	}
	if got := missing.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/problem+json") {
		t.Fatalf("GET deleted user Content-Type = %q, want problem details", got)
	}
	var problem struct {
		Status int    `json:"status"`
		Detail string `json:"detail"`
	}
	decodeJSON(t, missing, &problem)
	if problem.Status != http.StatusNotFound || problem.Detail != "user not found" {
		t.Fatalf("missing user problem = %+v, want 404 user not found", problem)
	}
}
