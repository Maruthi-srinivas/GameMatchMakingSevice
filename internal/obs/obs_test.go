package obs

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSkipPath(t *testing.T) {
	if !SkipPath("/healthz") || !SkipPath("/readyz") || !SkipPath("/metrics") {
		t.Fatal("ops paths should be skipped")
	}
	if SkipPath("/matchmaking/join") {
		t.Fatal("join should be traced and logged")
	}
}

type fakePinger struct {
	err error
}

func (f fakePinger) Ping(context.Context) error { return f.err }

func TestReadyHandlerOK(t *testing.T) {
	h := ReadyHandler(Pingers{Redis: fakePinger{}, DB: fakePinger{}})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Fatalf("body %s", rec.Body.String())
	}
}

func TestReadyHandlerDown(t *testing.T) {
	h := ReadyHandler(Pingers{Redis: fakePinger{err: errors.New("boom")}, DB: fakePinger{}})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d", rec.Code)
	}
}
