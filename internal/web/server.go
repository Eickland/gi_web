package web

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Server — HTTP-сервер сайта.
type Server struct {
	cfg         *Config
	root        string
	logger      *log.Logger
	mux         *http.ServeMux
	tpl         map[string]*template.Template
	static      http.Handler
	docs        *docCache
	baselines   *baselineCache
	squads      *squadCache
	constructor *constructorClient
	metrics     *metrics
	started     time.Time
}

// New собирает сервер: проверяет конфиг, раскрывает шаблоны коста,
// вшивает шаблоны и статику в бинарник.
func New(cfg *Config, contentRoot string, logger *log.Logger) (*Server, error) {
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	root, err := filepath.Abs(contentRoot)
	if err != nil {
		return nil, fmt.Errorf("каталог контента: %w", err)
	}
	info, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("каталог контента %s: %w", root, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("каталог контента %s — не каталог", root)
	}

	s := &Server{
		cfg:         cfg,
		root:        root,
		logger:      logger,
		tpl:         map[string]*template.Template{},
		docs:        newDocCache(8),
		baselines:   &baselineCache{entries: map[string]*baselineEntry{}},
		squads:      &squadCache{entries: map[string]*squadEntry{}},
		constructor: newConstructorClient(cfg.Site.Worker),
		metrics:     newMetrics(),
		started:     time.Now(),
	}
	if err := s.expandCosts(); err != nil {
		return nil, err
	}
	tpl, err := loadTemplates()
	if err != nil {
		return nil, err
	}
	s.tpl = tpl
	sub, err := fs.Sub(ui, "ui/static")
	if err != nil {
		return nil, err
	}
	s.static = http.FileServer(http.FS(sub))
	if path := strings.TrimSpace(os.Getenv("GIWEB_METRICS_FILE")); path != "" {
		if err := s.metrics.enablePersistence(path, logger); err != nil {
			s.logger.Printf("метрики: не удалось загрузить %s: %v", path, err)
		}
	}
	s.routes()
	s.logStartup()
	return s, nil
}

func loadTemplates() (map[string]*template.Template, error) {
	pages := []string{"home", "baseline", "docpage", "costs", "squad", "constructor", "soon", "error"}
	funcs := template.FuncMap{
		"num":    formatNum,
		"numf":   formatNumFloat,
		"num1":   formatFloat1,
		"pct":    formatPct,
		"plural": plural,
		"size":   formatSize,
		"date":   formatTime,
		"join":   strings.Join,
		"asset":  assetURL,
	}
	out := map[string]*template.Template{}
	for _, name := range pages {
		t, err := template.New("base").Funcs(funcs).ParseFS(ui,
			"ui/templates/base.html", "ui/templates/battlecard.html",
			"ui/templates/"+name+".html")
		if err != nil {
			return nil, fmt.Errorf("шаблон %s: %w", name, err)
		}
		out[name] = t
	}
	return out, nil
}

// assetURL добавляет к статическому файлу хеш содержимого. После пересборки
// сайта браузер получает новый URL и не использует старый CSS/JS из кеша.
func assetURL(name string) string {
	data, err := fs.ReadFile(ui, "ui/static/"+name)
	if err != nil {
		return "/static/" + name
	}
	sum := sha256.Sum256(data)
	return "/static/" + name + "?v=" + hex.EncodeToString(sum[:6])
}

func (s *Server) routes() {
	m := http.NewServeMux()
	m.HandleFunc("GET /{$}", s.handleHome)
	m.HandleFunc("GET /g/{group}", s.handleGroup)
	m.HandleFunc("GET /g/{group}/{doc}", s.handleSection)
	m.HandleFunc("GET /g/{group}/{doc}/full", s.handleFull)
	m.HandleFunc("GET /healthz", s.handleHealth)
	m.HandleFunc("GET /metrics", s.handleMetrics)
	m.HandleFunc("GET /static/", s.handleStatic)
	m.HandleFunc("/", s.handleCatchAll)
	s.mux = m
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/static/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	http.StripPrefix("/static/", s.static).ServeHTTP(w, r)
}

// Handler возвращает маршрутизатор с middleware.
func (s *Server) Handler() http.Handler {
	var h http.Handler = s.mux
	h = s.normalizePath(h)
	h = s.securityHeaders(h)
	h = s.accessLog(h)
	h = s.recoverPanic(h)
	return h
}

// Close сохраняет состояние метрик и останавливает фоновую запись.
func (s *Server) Close() {
	if s.metrics != nil {
		s.metrics.Close()
	}
}

func (s *Server) recoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				s.logger.Printf("паника на %s: %v", r.URL.Path, rec)
				http.Error(w, "internal server error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) normalizePath(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p != "/" && strings.HasSuffix(p, "/") && !strings.HasPrefix(p, "/static/") {
			u := *r.URL
			u.Path = strings.TrimSuffix(p, "/")
			target := u.Path
			if u.RawQuery != "" {
				target += "?" + u.RawQuery
			}
			http.Redirect(w, r, target, http.StatusMovedPermanently)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += n
	return n, err
}

func (s *Server) accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		s.metrics.observe(r, sw.status, time.Since(start))
		if r.URL.Path != "/metrics" {
			s.logger.Printf("%s %s → %d (%d Б, %s)", r.Method, r.URL.RequestURI(), sw.status,
				sw.bytes, time.Since(start).Round(time.Millisecond))
		}
	})
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, name string, p *page, status int) {
	t, ok := s.tpl[name]
	if !ok {
		s.logger.Printf("нет шаблона %q", name)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, "base", p); err != nil {
		s.logger.Printf("шаблон %s: %v", name, err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("Content-Length", strconv.Itoa(buf.Len()))
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = w.Write(buf.Bytes())
	}
}

func (s *Server) renderError(w http.ResponseWriter, r *http.Request, status int, message, detail string) {
	p := s.basePage()
	p.Title = message + " — " + s.cfg.Site.Title
	p.Description = detail
	p.Nav = true
	p.Crumbs = []crumb{{Name: "Группы", Href: "/"}}
	p.Status = strconv.Itoa(status)
	p.Message = message
	p.Detail = detail
	s.render(w, r, "error", p, status)
}

func (s *Server) handleCatchAll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		s.renderError(w, r, http.StatusMethodNotAllowed, "Метод не поддерживается",
			"Эта страница отдаётся только GET-запросом.")
		return
	}
	s.renderError(w, r, http.StatusNotFound, "Страница не найдена",
		"Такой страницы нет. Проверьте адрес или начните с групп отрядов.")
}

func (s *Server) basePage() *page {
	return &page{
		SiteTitle:   s.cfg.Site.Title,
		SiteTagline: s.cfg.Site.Tagline,
		Title:       s.cfg.Site.Title,
		Description: s.cfg.Site.Tagline,
	}
}

// baselineCache разбирает страницу базовой линии один раз на версию файла.
type baselineCache struct {
	mu      sync.Mutex
	entries map[string]*baselineEntry
}

type baselineEntry struct {
	mod  time.Time
	size int64
	b    *Baseline
	err  error
}

func (c *baselineCache) get(path string) (*Baseline, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.entries[path]; ok && e.mod.Equal(info.ModTime()) && e.size == info.Size() {
		return e.b, e.err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	b, parseErr := ParseBaseline(data)
	c.entries[path] = &baselineEntry{mod: info.ModTime(), size: info.Size(), b: b, err: parseErr}
	return b, parseErr
}

func (s *Server) fileOf(name string) (string, error) {
	return resolveFile(s.root, name)
}

func (s *Server) docPath(d *Doc) (string, error) {
	return s.fileOf(d.File)
}

func (s *Server) costPath(c *CostDoc) (string, error) {
	return s.fileOf(c.File)
}

func (s *Server) docAvailable(d *Doc) bool {
	if d.Status != statusActive {
		return false
	}
	if d.Kind == kindConstructor {
		return true
	}
	path, err := s.docPath(d)
	if err != nil {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func (s *Server) costAvailable(c *CostDoc) bool {
	path, err := s.costPath(c)
	if err != nil {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func (s *Server) baselineFor(d *Doc) (*Baseline, error) {
	path, err := s.docPath(d)
	if err != nil {
		return nil, err
	}
	return s.baselines.get(path)
}

func (s *Server) baselineDoc(g *Group) *Doc {
	for _, d := range g.Docs {
		if d.Kind == kindBaseline {
			return d
		}
	}
	return nil
}

func (s *Server) groupMeta(g *Group) string {
	d := s.baselineDoc(g)
	if d == nil {
		return ""
	}
	b, err := s.baselineFor(d)
	if err != nil {
		s.logger.Printf("сводка %s/%s: %v", g.ID, d.ID, err)
		return ""
	}
	return b.meta()
}

func (s *Server) groupMetaFull(g *Group) string {
	d := s.baselineDoc(g)
	if d == nil {
		return ""
	}
	b, err := s.baselineFor(d)
	if err != nil {
		return ""
	}
	meta := b.meta()
	if path, err := s.docPath(d); err == nil {
		if info, err := os.Stat(path); err == nil {
			meta += " · данные от " + formatTime(info.ModTime())
		}
	}
	return meta
}

func (s *Server) expandCosts() error {
	for gi := range s.cfg.Groups {
		g := &s.cfg.Groups[gi]
		for _, d := range g.Docs {
			if d.Kind != kindCosts {
				continue
			}
			byCost := map[int]*CostDoc{}
			for _, c := range d.Costs {
				c.ID = "cost-" + strconv.Itoa(c.Cost)
				if c.Title == "" {
					c.Title = fmt.Sprintf("Отряды на %d кост", c.Cost)
				}
				if g.Doc(c.ID) != nil {
					return fmt.Errorf("группа %q: id %q занят и страницей коста", g.ID, c.ID)
				}
				byCost[c.Cost] = c
			}
			if d.Glob != "" {
				matches, err := resolveGlob(s.root, d.Glob)
				if err != nil {
					return fmt.Errorf("группа %q, страница %q: %w", g.ID, d.ID, err)
				}
				for _, match := range matches {
					n, ok := costFromName(match)
					if !ok {
						continue
					}
					if _, exists := byCost[n]; exists {
						continue
					}
					byCost[n] = &CostDoc{
						Cost:  n,
						File:  match,
						Title: fmt.Sprintf("Отряды на %d кост", n),
						ID:    "cost-" + strconv.Itoa(n),
					}
				}
			}
			d.Costs = d.Costs[:0]
			for _, c := range byCost {
				d.Costs = append(d.Costs, c)
			}
			sort.Slice(d.Costs, func(i, j int) bool { return d.Costs[i].Cost < d.Costs[j].Cost })
		}
	}
	return nil
}

func (s *Server) logStartup() {
	s.logger.Printf("сайт %q, контент: %s", s.cfg.Site.Title, s.root)
	for gi := range s.cfg.Groups {
		g := &s.cfg.Groups[gi]
		s.logger.Printf("группа %s (%s), status=%s", g.ID, g.Name, g.Status)
		for _, d := range g.Docs {
			if d.Status != statusActive {
				s.logger.Printf("  %s: статус %s, файл не требуется", d.ID, d.Status)
				continue
			}
			if d.Kind == kindCosts {
				s.logger.Printf("  %s: страниц коста — %d", d.ID, len(d.Costs))
				for _, c := range d.Costs {
					s.logger.Printf("    %d кост: %s (%s)", c.Cost, c.Title, c.File)
				}
				continue
			}
			if d.Kind == kindConstructor {
				s.logger.Printf("  %s: конструктор, воркер %s", d.ID, s.constructor.base)
				continue
			}
			path, err := s.docPath(d)
			if err != nil {
				s.logger.Printf("  %s: %v", d.ID, err)
				continue
			}
			info, err := os.Stat(path)
			if err != nil {
				s.logger.Printf("  %s: ФАЙЛ НЕ НАЙДЕН %s", d.ID, path)
				continue
			}
			s.logger.Printf("  %s: %s (%s)", d.ID, path, formatSize(info.Size()))
			if d.Kind == kindBaseline {
				if b, err := s.baselineFor(d); err != nil {
					s.logger.Printf("  %s: сводка не разобрана: %v", d.ID, err)
				} else {
					s.logger.Printf("  %s: %d отрядов, %d ДД, %d персонажей", d.ID, b.Count, len(b.DDs), len(b.Chars))
				}
			}
			if d.Kind == kindSquad {
				if cards, err := s.squadFor(d); err != nil {
					s.logger.Printf("  %s: карточки не разобраны: %v", d.ID, err)
				} else {
					s.logger.Printf("  %s: %d отряд(ов) в боевых карточках", d.ID, len(cards.Teams))
				}
			}
		}
	}
}
