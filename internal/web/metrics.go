package web

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// metrics — маленький Prometheus-экспортёр без внешних зависимостей.
// Хранит только агрегаты и хеши IP (сырые адреса не сохраняются).
type metrics struct {
	mu sync.Mutex

	requests map[requestKey]int64
	pages    map[string]int64

	visits    int64
	uniqueAll map[string]struct{}
	uniqueDay map[string]int64
	today     string
	todayIPs  map[string]struct{}

	latencySum   float64
	latencyCount int64
	buckets      []float64
	bucketCounts []int64

	// Сохраняются только счётчики посещений и хеши IP. Requests и latency
	// намеренно сбрасываются при рестарте: Prometheus работает с ними через
	// rate/increase и сам учитывает сброс counter'а.
	path      string
	logger    *log.Logger
	dirty     bool
	saveEvery time.Duration
	stopCh    chan struct{}
	doneCh    chan struct{}
	closeOnce sync.Once
	saveMu    sync.Mutex

	started time.Time
}

type requestKey struct {
	method string
	status int
}

const metricsStateVersion = 1

// metricsState — формат файла состояния. В файле только SHA-256-хеши,
// исходные IP-адреса никуда не записываются.
type metricsState struct {
	Version   int              `json:"version"`
	Visits    int64            `json:"visits"`
	UniqueAll []string         `json:"unique_all"`
	UniqueDay map[string]int64 `json:"unique_day"`
	Today     string           `json:"today"`
	TodayIPs  []string         `json:"today_ips"`
}

func newMetrics() *metrics {
	return &metrics{
		requests:     map[requestKey]int64{},
		pages:        map[string]int64{},
		uniqueAll:    map[string]struct{}{},
		uniqueDay:    map[string]int64{},
		todayIPs:     map[string]struct{}{},
		buckets:      []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10},
		bucketCounts: make([]int64, 12),
		started:      time.Now(),
	}
}

// enablePersistence загружает сохранённое состояние и запускает фоновую
// запись. Ошибка загрузки возвращается, но запись всё равно включается:
// следующий удачный flush перезапишет повреждённый файл.
func (m *metrics) enablePersistence(path string, logger *log.Logger) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil
	}
	m.mu.Lock()
	m.path = path
	m.logger = logger
	m.saveEvery = 2 * time.Second
	m.mu.Unlock()

	loadErr := m.load(path)

	m.stopCh = make(chan struct{})
	m.doneCh = make(chan struct{})
	go m.saveLoop()
	return loadErr
}

func (m *metrics) load(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var state metricsState
	if err := json.Unmarshal(data, &state); err != nil {
		return err
	}
	if state.Version != metricsStateVersion {
		return fmt.Errorf("неизвестная версия файла метрик: %d", state.Version)
	}
	if state.Visits < 0 {
		return fmt.Errorf("отрицательное число посещений: %d", state.Visits)
	}
	uniqueAll := make(map[string]struct{}, len(state.UniqueAll))
	for _, hash := range state.UniqueAll {
		if hash != "" {
			uniqueAll[hash] = struct{}{}
		}
	}
	uniqueDay := make(map[string]int64, len(state.UniqueDay))
	for day, count := range state.UniqueDay {
		if day != "" && count > 0 {
			uniqueDay[day] = count
		}
	}
	today := time.Now().Format("2006-01-02")
	todayIPs := make(map[string]struct{})
	if state.Today == today {
		for _, hash := range state.TodayIPs {
			if hash != "" {
				todayIPs[hash] = struct{}{}
			}
		}
		if count := int64(len(todayIPs)); count > uniqueDay[today] {
			uniqueDay[today] = count
		}
	}

	m.mu.Lock()
	m.visits = state.Visits
	m.uniqueAll = uniqueAll
	m.uniqueDay = uniqueDay
	m.today = today
	m.todayIPs = todayIPs
	m.dirty = false
	m.mu.Unlock()
	return nil
}

func (m *metrics) snapshotLocked() metricsState {
	state := metricsState{
		Version:   metricsStateVersion,
		Visits:    m.visits,
		UniqueAll: make([]string, 0, len(m.uniqueAll)),
		UniqueDay: make(map[string]int64, len(m.uniqueDay)),
		Today:     m.today,
		TodayIPs:  make([]string, 0, len(m.todayIPs)),
	}
	for hash := range m.uniqueAll {
		state.UniqueAll = append(state.UniqueAll, hash)
	}
	for day, count := range m.uniqueDay {
		state.UniqueDay[day] = count
	}
	for hash := range m.todayIPs {
		state.TodayIPs = append(state.TodayIPs, hash)
	}
	sort.Strings(state.UniqueAll)
	sort.Strings(state.TodayIPs)
	return state
}

func (m *metrics) flush() error {
	m.saveMu.Lock()
	defer m.saveMu.Unlock()

	m.mu.Lock()
	if m.path == "" || !m.dirty {
		m.mu.Unlock()
		return nil
	}
	path := m.path
	state := m.snapshotLocked()
	m.dirty = false
	m.mu.Unlock()

	data, err := json.Marshal(state)
	if err == nil {
		err = writeMetricsFile(path, data)
	}
	if err != nil {
		m.mu.Lock()
		m.dirty = true
		m.mu.Unlock()
	}
	return err
}

func writeMetricsFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".giweb-metrics-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	cleanup := func() { _ = os.Remove(name) }
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(name, path); err != nil {
		cleanup()
		return err
	}
	return nil
}

func (m *metrics) saveLoop() {
	defer close(m.doneCh)
	ticker := time.NewTicker(m.saveEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			if err := m.flush(); err != nil {
				m.logf("метрики: не удалось сохранить состояние: %v", err)
			}
		case <-m.stopCh:
			return
		}
	}
}

func (m *metrics) logf(format string, args ...any) {
	m.mu.Lock()
	logger := m.logger
	m.mu.Unlock()
	if logger != nil {
		logger.Printf(format, args...)
	}
}

// Close останавливает фоновую запись и сохраняет последнее состояние.
func (m *metrics) Close() {
	m.closeOnce.Do(func() {
		if m.stopCh != nil {
			close(m.stopCh)
			<-m.doneCh
		}
		if err := m.flush(); err != nil {
			m.logf("метрики: не удалось сохранить состояние при остановке: %v", err)
		}
	})
}

func (m *metrics) observe(r *http.Request, status int, took time.Duration) {
	path := r.URL.Path
	if path == "/metrics" || path == "/healthz" || strings.HasPrefix(path, "/static/") {
		return
	}
	if status == 0 {
		status = http.StatusOK
	}
	seconds := took.Seconds()

	m.mu.Lock()
	defer m.mu.Unlock()

	m.requests[requestKey{r.Method, status}]++
	m.latencySum += seconds
	m.latencyCount++
	for i, le := range m.buckets {
		if seconds <= le {
			m.bucketCounts[i]++
		}
	}
	m.bucketCounts[len(m.buckets)]++

	if r.Method != http.MethodGet || !isPagePath(path) {
		return
	}

	m.visits++
	m.pages[metricPath(path)]++
	m.dirty = true

	ip := clientIP(r)
	if ip == "" {
		return
	}
	sum := sha256.Sum256([]byte(ip))
	hash := hex.EncodeToString(sum[:8])
	day := time.Now().Format("2006-01-02")
	if m.today != day {
		m.today = day
		m.todayIPs = map[string]struct{}{}
	}
	if _, ok := m.todayIPs[hash]; !ok {
		m.todayIPs[hash] = struct{}{}
		m.uniqueDay[day]++
		m.uniqueAll[hash] = struct{}{}
	}
}

func isPagePath(path string) bool {
	if path == "" {
		return false
	}
	if strings.HasPrefix(path, "/static/") || strings.HasPrefix(path, "/healthz") ||
		strings.HasPrefix(path, "/metrics") {
		return false
	}
	last := path[strings.LastIndex(path, "/")+1:]
	return !strings.Contains(last, ".")
}

func metricPath(path string) string {
	if path == "/" {
		return "/"
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) >= 3 && parts[0] == "g" {
		return "/g/" + parts[1] + "/" + parts[2]
	}
	return path
}

func clientIP(r *http.Request) string {
	if ip := strings.TrimSpace(r.Header.Get("X-Real-IP")); ip != "" {
		return ip
	}
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		if first := strings.TrimSpace(strings.Split(forwarded, ",")[0]); first != "" {
			return first
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

func (m *metrics) render() string {
	m.mu.Lock()
	defer m.mu.Unlock()

	var b strings.Builder
	b.WriteString("# HELP giweb_http_requests_total HTTP-запросы по методу и статусу.\n")
	b.WriteString("# TYPE giweb_http_requests_total counter\n")
	keys := make([]requestKey, 0, len(m.requests))
	for key := range m.requests {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].method != keys[j].method {
			return keys[i].method < keys[j].method
		}
		return keys[i].status < keys[j].status
	})
	for _, key := range keys {
		fmt.Fprintf(&b, "giweb_http_requests_total{method=%q,status=%q} %d\n",
			key.method, strconv.Itoa(key.status), m.requests[key])
	}

	b.WriteString("# HELP giweb_page_views_total Просмотры страниц.\n")
	b.WriteString("# TYPE giweb_page_views_total counter\n")
	paths := make([]string, 0, len(m.pages))
	for path := range m.pages {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		fmt.Fprintf(&b, "giweb_page_views_total{path=%q} %d\n", path, m.pages[path])
	}

	b.WriteString("# HELP giweb_visits_total Уникальные посещения (GET-страницы).\n")
	b.WriteString("# TYPE giweb_visits_total counter\n")
	fmt.Fprintf(&b, "giweb_visits_total %d\n", m.visits)

	b.WriteString("# HELP giweb_unique_ips Уникальные IP за день (хеши адресов).\n")
	b.WriteString("# TYPE giweb_unique_ips gauge\n")
	days := make([]string, 0, len(m.uniqueDay))
	for day := range m.uniqueDay {
		days = append(days, day)
	}
	sort.Strings(days)
	for _, day := range days {
		fmt.Fprintf(&b, "giweb_unique_ips{date=%q} %d\n", day, m.uniqueDay[day])
	}

	b.WriteString("# HELP giweb_unique_ips_total Уникальные IP за всё время.\n")
	b.WriteString("# TYPE giweb_unique_ips_total gauge\n")
	fmt.Fprintf(&b, "giweb_unique_ips_total %d\n", len(m.uniqueAll))

	b.WriteString("# HELP giweb_unique_ips_today Уникальные IP за текущий день.\n")
	b.WriteString("# TYPE giweb_unique_ips_today gauge\n")
	fmt.Fprintf(&b, "giweb_unique_ips_today %d\n", m.uniqueDay[m.today])

	b.WriteString("# HELP giweb_request_duration_seconds Длительность запросов.\n")
	b.WriteString("# TYPE giweb_request_duration_seconds histogram\n")
	for i, le := range m.buckets {
		fmt.Fprintf(&b, "giweb_request_duration_seconds_bucket{le=%q} %d\n",
			strconv.FormatFloat(le, 'g', -1, 64), m.bucketCounts[i])
	}
	fmt.Fprintf(&b, "giweb_request_duration_seconds_bucket{le=\"+Inf\"} %d\n",
		m.bucketCounts[len(m.buckets)])
	fmt.Fprintf(&b, "giweb_request_duration_seconds_sum %g\n", m.latencySum)
	fmt.Fprintf(&b, "giweb_request_duration_seconds_count %d\n", m.latencyCount)

	b.WriteString("# HELP giweb_uptime_seconds Время работы процесса.\n")
	b.WriteString("# TYPE giweb_uptime_seconds gauge\n")
	fmt.Fprintf(&b, "giweb_uptime_seconds %g\n", time.Since(m.started).Seconds())
	return b.String()
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(s.metrics.render()))
}
