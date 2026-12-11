package web

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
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

	started time.Time
}

type requestKey struct {
	method string
	status int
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
