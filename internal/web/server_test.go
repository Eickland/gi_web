package web

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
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

func TestStaticAssetsAreVersioned(t *testing.T) {
	s := newTestServer(t)
	body := do(s, http.MethodGet, "/", nil).Body.String()
	for _, want := range []string{
		"/static/app.css?v=", "/static/app.js?v=",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("нет версии статического файла %q", want)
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

func TestSoonDoc(t *testing.T) {
	cfg := &Config{
		Site: Site{Title: "Тест"},
		Groups: []Group{{
			ID: "liyue", Name: "Ли Юэ", Title: "Ли Юэ", Status: statusActive,
			Docs: []*Doc{
				{ID: "baseline", Title: "База", Kind: kindBaseline, File: "baseline.html"},
				{ID: "combat", Title: "Бой", Kind: kindSquad,
					Status: statusSoon, File: "missing.json"},
			},
		}},
	}
	s, err := New(cfg, "testdata", log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rr := do(s, http.MethodGet, "/g/liyue/combat", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("код %d", rr.Code)
	}
	body := rr.Body.String()
	for _, want := range []string{"Бой", "Раздел готовится", "скоро", "class=\"tabs\""} {
		if !strings.Contains(body, want) {
			t.Errorf("на странице готовящегося раздела нет %q", want)
		}
	}
}

func TestMetrics(t *testing.T) {
	s := newTestServer(t)
	if rr := do(s, http.MethodGet, "/", map[string]string{"X-Real-IP": "203.0.113.7"}); rr.Code != http.StatusOK {
		t.Fatalf("главная: код %d", rr.Code)
	}
	rr := do(s, http.MethodGet, "/metrics", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("metrics: код %d", rr.Code)
	}
	body := rr.Body.String()
	for _, want := range []string{
		"giweb_http_requests_total", `giweb_http_requests_total{method="GET",status="200"}`,
		`giweb_page_views_total{path="/"}`, "giweb_unique_ips{date=",
		"giweb_unique_ips_total 1", "giweb_visits_total 1",
		"giweb_request_duration_seconds_bucket", "giweb_uptime_seconds",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("в /metrics нет %q", want)
		}
	}
	if !strings.Contains(rr.Header().Get("Content-Type"), "text/plain") {
		t.Errorf("Content-Type = %q", rr.Header().Get("Content-Type"))
	}
}

func TestConstructorPage(t *testing.T) {
	s := newConstructorServer(t)
	rr := do(s, http.MethodGet, "/g/stellar/constructor", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("код %d", rr.Code)
	}
	body := rr.Body.String()
	for _, want := range []string{
		"Конструктор", "Тестовый боец", "Созвездие", "Оружие",
		"Артефакты", "Пресет сабстатов", "Пересчитать",
		"Боевая карточка", "3 / 4", "Стандартный",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("на странице конструктора нет %q", want)
		}
	}
}

func TestConstructorQuerySelectsOptions(t *testing.T) {
	s := newConstructorServer(t)
	rr := do(s, http.MethodGet,
		"/g/stellar/constructor?team=alpha&c_c0=2&w_c0=w1&a_c0=a1&p_c0=standard", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("код %d", rr.Code)
	}
	body := rr.Body.String()
	for _, want := range []string{
		`value="2" selected`, `value="w1" selected`,
		`value="a1" selected`, `value="standard" selected`,
		"Отряд Альфа C2", "Тестовый боец",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("нет выбранного варианта %q", want)
		}
	}
}

func TestConstructorFilterMarkup(t *testing.T) {
	s := newConstructorServer(t)
	rr := do(s, http.MethodGet, "/g/stellar/constructor", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("код %d", rr.Code)
	}
	body := rr.Body.String()
	for _, want := range []string{
		`id="constructor-filters"`, `id="constructor-chars-data"`,
		`data-chars="Тестовый боец|Второй боец"`, `/static/constructor.js`,
		`id="constructor-empty"`, `id="constructor-count"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("в разметке фильтра конструктора нет %q", want)
		}
	}
}

func TestConstructorShowsSummaryAndCollapsedDetails(t *testing.T) {
	s := newConstructorServer(t)
	rr := do(s, http.MethodGet, "/g/stellar/constructor", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("код %d", rr.Code)
	}
	body := rr.Body.String()
	summary := strings.Index(body, `class="constructor-summary"`)
	details := strings.Index(body, `id="constructor-details"`)
	battle := strings.Index(body, `id="battle-card"`)
	if summary < 0 || details < 0 || battle < 0 {
		t.Fatalf("нет карточек в разметке: summary=%d details=%d battle=%d",
			summary, details, battle)
	}
	if !(summary < details && details < battle) {
		t.Errorf("порядок карточек неверный: summary=%d details=%d battle=%d",
			summary, details, battle)
	}
	for _, want := range []string{
		"Карточка отряда", "constructor-summary",
		"Тестовая ротация", "Крупнейшие источники", "Удар",
		".constructor-summary .card",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("в обычной карточке нет %q", want)
		}
	}
	if strings.Contains(body, `id="constructor-details" open`) {
		t.Error("подробная карточка должна быть свёрнута по умолчанию")
	}
}

func newConstructorServer(t *testing.T) *Server {
	t.Helper()
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		switch r.URL.Path {
		case "/catalog":
			if r.URL.Query().Get("team") == "" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"teams": []map[string]any{
						{"id": "alpha", "name": "Отряд Альфа", "short_name": "Альфа",
							"characters": []string{"Тестовый боец", "Второй боец"}},
						{"id": "beta", "name": "Отряд Бета", "short_name": "Бета",
							"characters": []string{"Второй боец"}},
					},
				})
				return
			}
			name := "Отряд Альфа"
			if r.URL.Query().Get("team") == "beta" {
				name = "Отряд Бета"
			}
			_ = json.NewEncoder(w).Encode(constructorTestTeam(name))
		case "/card":
			var request constructorRequest
			_ = json.NewDecoder(r.Body).Decode(&request)
			title := "Отряд Альфа"
			if request.Characters["c0"].Constellation == "2" {
				title = "Отряд Альфа C2"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"card":         constructorTestCard(title),
				"summary_html": constructorTestSummaryHTML(title),
				"summary_css":  ".constructor-summary .card { background: #17181d; }",
				"warnings":     []string{},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(worker.Close)

	cfg, err := LoadConfig("testdata/content.json")
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	cfg.Site.Worker = worker.URL
	s, err := New(cfg, "testdata", log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return s
}

func constructorTestTeam(name string) map[string]any {
	return map[string]any{
		"id":   "alpha",
		"name": name,
		"characters": []any{map[string]any{
			"id": "c0", "name": "Тестовый боец",
			"element": "electro", "element_label": "Электро",
			"options": map[string]any{
				"constellations": []any{
					map[string]string{"id": "0", "label": "C0"},
					map[string]string{"id": "1", "label": "C1"},
					map[string]string{"id": "2", "label": "C2"},
				},
				"weapons": []any{
					map[string]string{"id": "w0", "label": "Меч"},
					map[string]string{"id": "w1", "label": "Лук"},
				},
				"artifacts": []any{
					map[string]string{"id": "a0", "label": "Набор"},
					map[string]string{"id": "a1", "label": "Другой набор"},
				},
				"presets": []any{
					map[string]string{"id": "standard", "label": "Стандартный"},
					map[string]string{"id": "crit", "label": "Крит-максимум"},
				},
			},
			"selected": map[string]string{
				"constellation": "0", "weapon": "w0",
				"artifacts": "a0", "preset": "standard",
			},
		}},
	}
}

func constructorTestCard(name string) map[string]any {
	return map[string]any{
		"id": "alpha", "name": name, "short_name": "Тестовый боец",
		"dps": 12345.0, "dpr": 67890.0, "rotation_time": 5.5,
		"window_common": true, "window": "на поле",
		"characters": []any{map[string]any{
			"name": "Тестовый боец", "element": "electro",
			"element_label": "Электро", "role": "ДД",
			"constellation": 0, "weapon": "Меч", "refinement": 1,
			"artifacts": []string{"Набор"}, "share": 0.5, "damage": 6000.0,
			"buffs": 2, "buff_list": []string{"Бафф"},
			"window": "на поле",
			"stats": []any{map[string]string{
				"label": "АТК", "value": "1 234", "base": "1 000", "delta": "+234",
			}},
			"all_stats": []any{},
			"substats": map[string]any{
				"useful": 3, "total": 4, "dead": 1,
				"items": []any{map[string]any{
					"label": "Крит", "count": 3, "useful": true,
				}},
			},
		}},
	}
}

func constructorTestSummaryHTML(name string) string {
	return `<section class="card" data-name="` + name + `">` +
		`<h2>` + name + `</h2>` +
		`<p class="rot">Тестовая ротация</p>` +
		`<aside class="info"><h4>Крупнейшие источники</h4>` +
		`<ul class="top"><li><span>Удар</span><b>5000</b></li></ul></aside>` +
		`</section>`
}

func TestSquadPage(t *testing.T) {
	s := newTestServer(t)
	rr := do(s, http.MethodGet, "/g/stellar/combat", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("код %d", rr.Code)
	}
	body := rr.Body.String()
	for _, want := range []string{
		"Боевая карточка", "Отряд Альфа", "Тестовый боец", "Электро",
		"Полезные сабстаты", "3 / 4", "1 234", "Балласт: 1",
		"Все статы (2)", "Баффы: 12", "DPS",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("на боевой карточке нет %q", want)
		}
	}
	if !strings.Contains(body, `value="alpha" data-chars="Тестовый боец" selected`) {
		t.Error("первый отряд не выбран по умолчанию")
	}
}

func TestSquadTeamQuery(t *testing.T) {
	s := newTestServer(t)
	rr := do(s, http.MethodGet, "/g/stellar/combat?team=beta", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("код %d", rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(body, "Отряд Бета") {
		t.Error("выбранный отряд не показан")
	}
	if !strings.Contains(body, `value="beta" data-chars="Второй боец" selected`) {
		t.Error("отряд из ?team= не выбран")
	}
	if strings.Contains(body, "Отряд Альфа</h3>") {
		t.Error("показаны два отряда одновременно")
	}
}

func TestSquadFilterSelectsTeam(t *testing.T) {
	s := newTestServer(t)
	rr := do(s, http.MethodGet, "/g/stellar/combat?inc="+url.QueryEscape("Второй боец"), nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("код %d", rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(body, "Отряд Бета") {
		t.Error("фильтр не выбрал отряд с нужным персонажем")
	}
	if !strings.Contains(body, `value="beta" data-chars="Второй боец" selected`) {
		t.Error("отряд beta не выбран после фильтра")
	}
	if strings.Contains(body, `value="alpha" data-chars="Тестовый боец" selected`) {
		t.Error("отряд alpha остался выбранным")
	}
}

func TestSquadFilterEmpty(t *testing.T) {
	s := newTestServer(t)
	rr := do(s, http.MethodGet, "/g/stellar/combat?inc="+url.QueryEscape("Тестовый боец")+
		"&inc="+url.QueryEscape("Второй боец"), nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("код %d", rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(body, "Под этот фильтр не подходит ни один отряд") {
		t.Error("нет сообщения о пустом фильтре")
	}
	if strings.Contains(body, `id="battle-card"`) {
		t.Error("карточка показана при пустом фильтре")
	}
	if !strings.Contains(body, `id="squad-chars-data"`) {
		t.Error("нет данных для чипов фильтра")
	}
}

func TestSquadFilterUnknownNameIgnored(t *testing.T) {
	s := newTestServer(t)
	rr := do(s, http.MethodGet, "/g/stellar/combat?inc="+url.QueryEscape("Нет такого"), nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("код %d", rr.Code)
	}
	body := rr.Body.String()
	if !strings.Contains(body, "Отряд Альфа") {
		t.Error("неизвестный фильтр не был проигнорирован")
	}
	if !strings.Contains(body, `value="alpha" data-chars="Тестовый боец" selected`) {
		t.Error("после неизвестного фильтра не выбран первый отряд")
	}
}

func TestSquadFilterChipsJSON(t *testing.T) {
	s := newTestServer(t)
	rr := do(s, http.MethodGet, "/g/stellar/combat", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("код %d", rr.Code)
	}
	body := rr.Body.String()
	for _, want := range []string{
		`id="squad-chars-data"`, `"name":"Тестовый боец"`,
		`"name":"Второй боец"`, `id="squad-filters"`, `id="squad-form"`,
		`data-chars="Тестовый боец"`, `/static/squad.js`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("в разметке фильтра нет %q", want)
		}
	}
}

func TestSquadFullUnavailable(t *testing.T) {
	s := newTestServer(t)
	rr := do(s, http.MethodGet, "/g/stellar/combat/full", nil)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("код %d, want 404", rr.Code)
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
