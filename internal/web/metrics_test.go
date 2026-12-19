package web

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func visitMetric(t *testing.T, m *metrics, ip string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/g/stellar/baseline", nil)
	req.RemoteAddr = ip + ":1234"
	m.observe(req, http.StatusOK, time.Millisecond)
}

func TestMetricsPersistenceAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "metrics.json")
	logger := log.New(io.Discard, "", 0)

	first := newMetrics()
	if err := first.enablePersistence(path, logger); err != nil {
		t.Fatalf("enablePersistence: %v", err)
	}
	visitMetric(t, first, "203.0.113.7")
	first.Close()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("файл метрик не создан: %v", err)
	}
	if strings.Contains(string(data), "203.0.113.7") {
		t.Error("в файле метрик обнаружен исходный IP")
	}
	var state metricsState
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatalf("файл метрик не JSON: %v", err)
	}
	if state.Version != metricsStateVersion || state.Visits != 1 {
		t.Errorf("неожиданное состояние: %+v", state)
	}

	second := newMetrics()
	if err := second.enablePersistence(path, logger); err != nil {
		t.Fatalf("enablePersistence после рестарта: %v", err)
	}
	body := second.render()
	for _, want := range []string{
		"giweb_visits_total 1",
		"giweb_unique_ips_total 1",
		"giweb_unique_ips_today 1",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("после рестарта нет %q", want)
		}
	}

	visitMetric(t, second, "203.0.113.7")
	visitMetric(t, second, "203.0.113.8")
	body = second.render()
	for _, want := range []string{
		"giweb_visits_total 3",
		"giweb_unique_ips_total 2",
		"giweb_unique_ips_today 2",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("после второго визита нет %q", want)
		}
	}
	second.Close()

	third := newMetrics()
	if err := third.enablePersistence(path, logger); err != nil {
		t.Fatalf("enablePersistence после второго рестарта: %v", err)
	}
	defer third.Close()
	body = third.render()
	for _, want := range []string{
		"giweb_visits_total 3",
		"giweb_unique_ips_total 2",
		"giweb_unique_ips_today 2",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("после второго рестарта нет %q", want)
		}
	}
}

func TestMetricsPersistenceDropsStaleTodaySet(t *testing.T) {
	path := filepath.Join(t.TempDir(), "metrics.json")
	state := metricsState{
		Version:   metricsStateVersion,
		Visits:    5,
		UniqueAll: []string{"aaaaaaaaaaaaaaaa"},
		UniqueDay: map[string]int64{"2000-01-01": 1},
		Today:     "2000-01-01",
		TodayIPs:  []string{"aaaaaaaaaaaaaaaa"},
	}
	data, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	m := newMetrics()
	if err := m.enablePersistence(path, log.New(io.Discard, "", 0)); err != nil {
		t.Fatalf("enablePersistence: %v", err)
	}
	defer m.Close()
	body := m.render()
	for _, want := range []string{
		"giweb_visits_total 5",
		"giweb_unique_ips_total 1",
		"giweb_unique_ips_today 0",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("после загрузки старого файла нет %q", want)
		}
	}
}

func TestServerMetricsPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "metrics.json")
	t.Setenv("GIWEB_METRICS_FILE", path)

	first := newTestServer(t)
	rr := do(first, http.MethodGet, "/", map[string]string{"X-Real-IP": "203.0.113.9"})
	if rr.Code != http.StatusOK {
		t.Fatalf("главная: код %d", rr.Code)
	}
	first.Close()

	second := newTestServer(t)
	defer second.Close()
	rr = do(second, http.MethodGet, "/metrics", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("metrics: код %d", rr.Code)
	}
	body := rr.Body.String()
	for _, want := range []string{
		"giweb_visits_total 1",
		"giweb_unique_ips_total 1",
		"giweb_unique_ips_today 1",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("после пересоздания сервера нет %q", want)
		}
	}
}
