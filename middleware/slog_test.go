package middleware

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Pavan-Silva/go-zen/v2"
)

func TestSlogLogger_PanicsOnMultipleLoggers(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("SlogLogger should panic on more than one logger")
		}
	}()
	SlogLogger(slog.Default(), slog.Default())
}

func TestSlogLogger_Fields(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))

	app := zen.New(":0")
	app.Use(RequestID(), SlogLogger(logger))
	app.GET("/logged", func(c zen.Ctx) error { return c.String(201, "ok") })

	req := httptest.NewRequest("GET", "/logged", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 201 {
		t.Fatalf("status = %d, want 201", w.Code)
	}

	var record map[string]any
	if err := json.Unmarshal(buf.Bytes(), &record); err != nil {
		t.Fatalf("invalid log JSON %q: %v", buf.String(), err)
	}
	for key, want := range map[string]any{
		"msg":    "http request",
		"level":  "INFO",
		"method": "GET",
		"path":   "/logged",
		"status": float64(201),
	} {
		if record[key] != want {
			t.Errorf("%s = %v, want %v (log: %s)", key, record[key], want, buf.String())
		}
	}
	if id, ok := record["request_id"].(string); !ok || id == "" {
		t.Errorf("missing request_id in log: %s", buf.String())
	}
	if _, ok := record["duration"]; !ok {
		t.Errorf("missing duration in log: %s", buf.String())
	}
	if _, ok := record["ip"]; !ok {
		t.Errorf("missing ip in log: %s", buf.String())
	}
}

func TestSlogLogger_ErrorLevel(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))

	app := zen.New(":0")
	app.Use(SlogLogger(logger))
	app.GET("/boom", func(c zen.Ctx) error {
		return &zen.HTTPError{Status: http.StatusBadRequest, Message: "bad input"}
	})

	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/boom", nil))

	var record map[string]any
	if err := json.Unmarshal(buf.Bytes(), &record); err != nil {
		t.Fatalf("invalid log JSON %q: %v", buf.String(), err)
	}
	if record["level"] != "ERROR" {
		t.Errorf("level = %v, want ERROR (log: %s)", record["level"], buf.String())
	}
	if got, _ := record["error"].(string); got != "bad input" {
		t.Errorf("error = %v, want bad input (log: %s)", record["error"], buf.String())
	}
	if _, ok := record["request_id"]; ok {
		t.Errorf("unexpected request_id without RequestID middleware: %s", buf.String())
	}
}
