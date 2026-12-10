package web

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	cfg, err := LoadConfig("testdata/content.json")
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	s, err := New(cfg, "testdata", log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return s
}

func do(s *Server, method, path string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rr := httptest.NewRecorder()
	s.Handler().ServeHTTP(rr, req)
	return rr
}

func TestHome(t *testing.T) {
	s := newTestServer(t)
	rr := do(s, http.MethodGet, "/", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("код %d", rr.Code)
	}
	body := rr.Body.String()
	for _, want := range []string{"Тестовый сайт", "Звёздные", "Лунные", "32 отряда", "3 ДД", "готовится"} {
		if !strings.Contains(body, want) {
			t.Errorf("на главной нет %q", want)
		}
	}
}

func TestBaselineCatalog(t *testing.T) {
	s := newTestServer(t)
	rr := do(s, http.MethodGet, "/g/stellar", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("код %d", rr.Code)
	}
	body := rr.Body.String()
	for _, want := range []string{
		"data-catalog", "Сандроне", "Сайно", "249\u00a0743",
		`id="chars-data"`, `"name":"Сандроне"`, "/g/stellar/baseline/full",
		"Показать отряды", "data-total=",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("в каталоге нет %q", want)
		}
	}
	if strings.Contains(body, "&quot;name&quot;") {
		t.Error("JSON персонажей экранирован как HTML")
	}
}

func TestDocOverview(t *testing.T) {
	s := newTestServer(t)
	rr := do(s, http.MethodGet, "/g/stellar/rosters", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("код %d", rr.Code)
	}
	body := rr.Body.String()
	for _, want := range []string{"848", "Ростеры", "/g/stellar/rosters/full", "Открыть страницу"} {
		if !strings.Contains(body, want) {
			t.Errorf("на странице ростеров нет %q", want)
		}
	}
}

func TestDocFullWithInjection(t *testing.T) {
	s := newTestServer(t)
	rr := do(s, http.MethodGet, "/g/stellar/baseline/full", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("код %d", rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(body, "class=\"gw-back\"") {
		t.Fatal("панель возврата не вставлена")
	}
	if !strings.Contains(body, "href=\"/g/stellar/baseline\"") {
		t.Error("ссылка возврата ведёт не туда")
	}
	if !strings.Contains(body, "Сандроне") {
		t.Error("потерялось содержимое исходной страницы")
	}
	etag := rr.Header().Get("ETag")
	if etag == "" {
		t.Fatal("нет ETag")
	}

	again := do(s, http.MethodGet, "/g/stellar/baseline/full", map[string]string{"If-None-Match": etag})
	if again.Code != http.StatusNotModified {
		t.Errorf("повтор с ETag: код %d, want 304", again.Code)
	}
}

func TestDocFullGzip(t *testing.T) {
	s := newTestServer(t)
	rr := do(s, http.MethodGet, "/g/stellar/baseline/full", map[string]string{"Accept-Encoding": "gzip"})
	if rr.Code != http.StatusOK {
		t.Fatalf("код %d", rr.Code)
	}
	if enc := rr.Header().Get("Content-Encoding"); enc != "gzip" {
		t.Fatalf("Content-Encoding = %q", enc)
	}
	zr, err := gzip.NewReader(rr.Body)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "gw-back") {
		t.Error("в распакованной странице нет панели возврата")
	}
}

func TestHead(t *testing.T) {
	s := newTestServer(t)
	rr := do(s, http.MethodHead, "/g/stellar/baseline/full", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("код %d", rr.Code)
	}
	if rr.Body.Len() != 0 {
		t.Errorf("у HEAD есть тело: %d байт", rr.Body.Len())
	}
	if rr.Header().Get("Content-Length") == "" {
		t.Error("у HEAD нет Content-Length")
	}
}

func TestCosts(t *testing.T) {
	s := newTestServer(t)
	rr := do(s, http.MethodGet, "/g/stellar/cost", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("код %d", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "5 кост") {
		t.Errorf("нет коста 5: %s", rr.Body.String())
	}
	rr = do(s, http.MethodGet, "/g/stellar/cost-5", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("страница коста: код %d", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "Отряды на 5 кост") {
		t.Error("на странице коста нет заголовка")
	}
	rr = do(s, http.MethodGet, "/g/stellar/cost-5/full", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("полная страница коста: код %d", rr.Code)
	}
}

func TestSoonGroup(t *testing.T) {
	s := newTestServer(t)
	rr := do(s, http.MethodGet, "/g/lunar", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("код %d", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "Раздел появится") {
		t.Error("нет пояснения для готовящейся группы")
	}
}

func TestNotFound(t *testing.T) {
	s := newTestServer(t)
	for _, path := range []string{"/nope", "/g/nope", "/g/stellar/nope", "/g/stellar/nope/full"} {
		if rr := do(s, http.MethodGet, path, nil); rr.Code != http.StatusNotFound {
			t.Errorf("%s: код %d, want 404", path, rr.Code)
		}
	}
}

func TestMethodNotAllowed(t *testing.T) {
	s := newTestServer(t)
	rr := do(s, http.MethodPost, "/", nil)
	if rr.Code != http.StatusMethodNotAllowed {
		t.Errorf("код %d, want 405", rr.Code)
	}
	if allow := rr.Header().Get("Allow"); !strings.Contains(allow, "GET") {
		t.Errorf("Allow = %q", allow)
	}
}

func TestTrailingSlash(t *testing.T) {
	s := newTestServer(t)
	rr := do(s, http.MethodGet, "/g/stellar/", nil)
	if rr.Code != http.StatusMovedPermanently {
		t.Fatalf("код %d, want 301", rr.Code)
	}
	if loc := rr.Header().Get("Location"); loc != "/g/stellar" {
		t.Errorf("Location = %q", loc)
	}
}

func TestHealth(t *testing.T) {
	s := newTestServer(t)
	rr := do(s, http.MethodGet, "/healthz", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("код %d", rr.Code)
	}
	var resp struct {
		Status string `json:"status"`
		Docs   []struct {
			Available bool `json:"available"`
		} `json:"docs"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Status != "ok" {
		t.Errorf("status = %q", resp.Status)
	}
	if len(resp.Docs) == 0 {
		t.Error("в health нет страниц")
	}
	for _, d := range resp.Docs {
		if !d.Available {
			t.Error("в health есть недоступная страница")
		}
	}
}

func TestStatic(t *testing.T) {
	s := newTestServer(t)
	rr := do(s, http.MethodGet, "/static/app.css", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("код %d", rr.Code)
	}
	if !strings.Contains(rr.Body.String(), "--bg") {
		t.Error("отдался не тот файл")
	}
}
