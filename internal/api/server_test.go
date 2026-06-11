package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AmirDezyani/xui-seller/internal/db"
	"github.com/AmirDezyani/xui-seller/internal/orders"
	"github.com/AmirDezyani/xui-seller/internal/settings"
)

const (
	testOperatorUser = "admin"
	testOperatorPass = "secret123"
)

func newTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := "file:" + strings.ReplaceAll(t.Name(), "/", "_") + "?mode=memory&cache=shared&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	conn, err := db.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if _, err := db.Migrate(context.Background(), conn); err != nil {
		t.Fatal(err)
	}
	return conn
}

// newTestServer boots a Server over an in-memory DB with a seeded
// operator. Callers tweak srv.deps before issuing requests if needed.
func newTestServer(t *testing.T) (*Server, *sql.DB) {
	t.Helper()
	conn := newTestDB(t)
	if err := EnsureOperator(context.Background(), conn, testOperatorUser, testOperatorPass); err != nil {
		t.Fatal(err)
	}
	boot, err := settings.New(conn).Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	srv := New(Deps{
		DB:           conn,
		Settings:     settings.New(conn),
		Orders:       orders.New(conn),
		BootSettings: boot,
		Status:       NewStatusBoard("test"),
		ListenAddr:   "127.0.0.1:0",
		SessionTTL:   time.Hour,
	})
	return srv, conn
}

// do drives the handler with an optional JSON body and session cookie.
func do(t *testing.T, srv *Server, method, path, body, cookie string) *httptest.ResponseRecorder {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rd)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: sessionCookie, Value: cookie})
	}
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return rec
}

// login authenticates with the seeded operator and returns the raw
// session token from the Set-Cookie header.
func login(t *testing.T, srv *Server) string {
	t.Helper()
	rec := do(t, srv, http.MethodPost, "/api/login",
		`{"username":"`+testOperatorUser+`","password":"`+testOperatorPass+`"}`, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("login: status %d body %s", rec.Code, rec.Body.String())
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookie && c.Value != "" {
			return c.Value
		}
	}
	t.Fatal("login did not set a session cookie")
	return ""
}

func decodeJSON[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode response %q: %v", rec.Body.String(), err)
	}
	return v
}
