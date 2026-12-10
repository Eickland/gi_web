package web

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"hash/fnv"
	"html"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
)

// injectionVersion меняется, когда меняется вставляемая в готовые страницы
// панель — чтобы кеш сжатых версий не отдавал старую разметку.
const injectionVersion = "1"

// backCSS — панель возврата, вставляемая в готовые страницы проекта.
// Страницы самодостаточны и не подключают app.css, поэтому стили здесь.
const backCSS = `a.gw-back{position:fixed;left:16px;bottom:16px;z-index:9999;display:inline-flex;align-items:center;gap:6px;font:600 13px/1.2 "Segoe UI",system-ui,-apple-system,Arial,sans-serif;color:#f1e8d2;background:#17181d;border:1px solid #e6d7a3;border-radius:4px;padding:8px 11px;text-decoration:none;box-shadow:0 6px 18px rgba(0,0,0,.45)}a.gw-back:hover{background:#b3202b;border-color:#b3202b;color:#f4e6c8}a.gw-back:focus-visible{outline:2px solid #f0d98a;outline-offset:2px}.gw-back-full{display:none}@media(min-width:720px){.gw-back-short{display:none}.gw-back-full{display:inline}}@media print{a.gw-back{display:none}}`

// docCache хранит сжатые версии тяжёлых страниц: 17 МБ HTML на каждый
// запрос сжимать заново слишком дорого.
type docCache struct {
	mu    sync.Mutex
	items map[string][]byte
	order []string
	max   int
}

func newDocCache(max int) *docCache {
	return &docCache{items: map[string][]byte{}, max: max}
}

func (c *docCache) get(key string, build func() ([]byte, error)) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if b, ok := c.items[key]; ok {
		return b, nil
	}
	b, err := build()
	if err != nil {
		return nil, err
	}
	if len(c.order) >= c.max {
		old := c.order[0]
		c.order = c.order[1:]
		delete(c.items, old)
	}
	c.items[key] = b
	c.order = append(c.order, key)
	return b, nil
}

// injectBack добавляет в готовую страницу плавающую ссылку на раздел сайта.
// Оформление намеренно повторяет палитру самих страниц.
func injectBack(page []byte, href, fullLabel, shortLabel string) []byte {
	var snippet strings.Builder
	snippet.WriteString("\n<style>")
	snippet.WriteString(backCSS)
	snippet.WriteString("</style>\n<a class=\"gw-back\" href=\"")
	snippet.WriteString(html.EscapeString(href))
	snippet.WriteString("\">← <span class=\"gw-back-full\">")
	snippet.WriteString(html.EscapeString(fullLabel))
	snippet.WriteString("</span><span class=\"gw-back-short\">")
	snippet.WriteString(html.EscapeString(shortLabel))
	snippet.WriteString("</span></a>\n")

	idx := bytes.LastIndex(page, []byte("</body>"))
	if idx < 0 {
		idx = len(page)
	}
	out := make([]byte, 0, len(page)+snippet.Len())
	out = append(out, page[:idx]...)
	out = append(out, snippet.String()...)
	out = append(out, page[idx:]...)
	return out
}

func gzipBytes(b []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(b); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func acceptsGzip(r *http.Request) bool {
	for _, part := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		name := strings.TrimSpace(strings.SplitN(part, ";", 2)[0])
		if strings.EqualFold(name, "gzip") {
			return true
		}
	}
	return false
}

func hashString(s string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(s))
	return h.Sum64()
}

// serveDocument отдаёт готовую страницу проекта с панелью возврата.
func (s *Server) serveDocument(w http.ResponseWriter, r *http.Request, href, fullLabel, shortLabel, path string) {
	info, err := os.Stat(path)
	if err != nil {
		s.logger.Printf("документ %s: %v", path, err)
		s.renderError(w, r, http.StatusInternalServerError, "Страница не выгружена",
			"Файл этой страницы не найден на сервере. Раздел обновится, когда файл появится.")
		return
	}
	if info.IsDir() {
		s.logger.Printf("документ %s: это каталог, а не файл", path)
		s.renderError(w, r, http.StatusInternalServerError, "Страница не выгружена",
			"Вместо файла страницы на сервере лежит каталог.")
		return
	}

	etag := fmt.Sprintf(`W/"%x-%x-%x-%s"`, info.ModTime().UnixNano(), info.Size(),
		hashString(href), injectionVersion)
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-cache")
	if match := r.Header.Get("If-None-Match"); match != "" && match == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		s.logger.Printf("документ %s: %v", path, err)
		s.renderError(w, r, http.StatusInternalServerError, "Страница не выгружена",
			"Не удалось прочитать файл страницы.")
		return
	}
	page := injectBack(raw, href, fullLabel, shortLabel)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Vary", "Accept-Encoding")

	if r.Method == http.MethodHead {
		w.Header().Set("Content-Length", strconv.Itoa(len(page)))
		w.WriteHeader(http.StatusOK)
		return
	}

	if acceptsGzip(r) {
		key := etag + "|" + path
		gz, err := s.docs.get(key, func() ([]byte, error) { return gzipBytes(page) })
		if err == nil {
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Set("Content-Length", strconv.Itoa(len(gz)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(gz)
			return
		}
		s.logger.Printf("gzip %s: %v", path, err)
	}

	w.Header().Set("Content-Length", strconv.Itoa(len(page)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(page)
}
