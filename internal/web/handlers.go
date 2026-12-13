package web

import (
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

// page — общие данные для всех шаблонов.
type page struct {
	SiteTitle   string
	SiteTagline string
	Title       string
	Description string
	Nav         bool

	Crumbs []crumb
	Tabs   []tab
	TabID  string

	Group     *Group
	GroupMeta string

	Groups []groupLink

	Catalog     *catalog
	Doc         *Doc
	DocMeta     []fact
	DocHref     string
	DocNote     string
	Costs       []costLink
	Squad       *squadView
	Constructor *constructorView

	Status  string
	Message string
	Detail  string
}

type crumb struct {
	Name string
	Href string
}

type tab struct {
	ID      string
	Title   string
	Href    string
	Active  bool
	Missing bool
	Status  string
}

type groupLink struct {
	Name   string
	Meta   string
	Href   string
	Active bool
	Status string
}

type fact struct {
	Name  string
	Value string
}

type catalog struct {
	DDs       []ddVM
	Count     int
	CharsJSON template.JS
	FullHref  string
}

type ddVM struct {
	Name       string
	Total      int
	CountLabel string
	Teams      []teamVM
}

type teamVM struct {
	Label string
	Chars string
	DPS   string
	Rot   string
	Bar   string
}

type costLink struct {
	Cost int
	Href string
	Meta string
}

type charJSON struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

var (
	teamsCountRe = regexp.MustCompile(`(\d+)\s+отряд`)
	rostersRe    = regexp.MustCompile(`(\d+)\s+ростер`)
	maxCostRe    = regexp.MustCompile(`кост до\s+(\d+)`)
)

func (s *Server) handleHome(w http.ResponseWriter, r *http.Request) {
	p := s.basePage()
	for gi := range s.cfg.Groups {
		g := &s.cfg.Groups[gi]
		gl := groupLink{Name: g.Name, Meta: g.Summary}
		switch g.Status {
		case statusActive:
			gl.Active = true
			gl.Href = "/g/" + g.ID
			if meta := s.groupMeta(g); meta != "" {
				gl.Meta = meta
			}
		case statusSoon:
			gl.Status = "готовится"
		default:
			gl.Status = "в планах"
		}
		if gl.Status != "" && gl.Meta == "" {
			gl.Meta = "Раздел появится позже."
		}
		p.Groups = append(p.Groups, gl)
	}
	s.render(w, r, "home", p, http.StatusOK)
}

func (s *Server) handleGroup(w http.ResponseWriter, r *http.Request) {
	g := s.cfg.Group(r.PathValue("group"))
	if g == nil {
		s.renderError(w, r, http.StatusNotFound, "Группа не найдена",
			"Такой группы отрядов нет. Начните со списка групп.")
		return
	}
	if g.Status != statusActive || len(g.Docs) == 0 {
		p := s.basePage()
		p.Nav = true
		p.Title = g.Title + " — " + s.cfg.Site.Title
		p.Description = g.Summary
		p.Group = g
		p.Crumbs = []crumb{{Name: "Группы", Href: "/"}, {Name: g.Name}}
		p.Message = g.Note
		if p.Message == "" {
			p.Message = "Раздел ещё не готов. Он появится, когда будут готовы расчёты."
		}
		s.render(w, r, "soon", p, http.StatusOK)
		return
	}
	s.renderDoc(w, r, g, g.Docs[0], g.Docs[0].ID)
}

func (s *Server) handleSection(w http.ResponseWriter, r *http.Request) {
	g := s.cfg.Group(r.PathValue("group"))
	if g == nil {
		s.renderError(w, r, http.StatusNotFound, "Группа не найдена",
			"Такой группы отрядов нет.")
		return
	}
	id := r.PathValue("doc")
	if d := g.Doc(id); d != nil {
		s.renderDoc(w, r, g, d, d.ID)
		return
	}
	if parent, cost := s.findCost(g, id); cost != nil {
		s.renderCostDoc(w, r, g, parent, cost)
		return
	}
	s.renderError(w, r, http.StatusNotFound, "Страница не найдена",
		"В этой группе нет такой страницы.")
}

func (s *Server) renderDoc(w http.ResponseWriter, r *http.Request, g *Group, d *Doc, tabID string) {
	p := s.basePage()
	p.Nav = true
	p.Group = g
	p.TabID = tabID
	p.Tabs = s.tabs(g, tabID)
	p.GroupMeta = s.groupMetaFull(g)
	p.Crumbs = []crumb{
		{Name: "Группы", Href: "/"},
		{Name: g.Name, Href: "/g/" + g.ID},
		{Name: d.Title},
	}
	p.Title = d.Title + " — " + g.Name + " — " + s.cfg.Site.Title
	p.Description = d.Lead
	p.Doc = d

	if d.Status != statusActive {
		p.Message = "Раздел готовится. Пока доступна только базовая линия."
		s.render(w, r, "soon", p, http.StatusOK)
		return
	}

	switch d.Kind {
	case kindBaseline:
		b, err := s.baselineFor(d)
		if err != nil {
			s.logger.Printf("сводка %s/%s: %v", g.ID, d.ID, err)
			s.renderError(w, r, http.StatusInternalServerError, "Данные не загружены",
				"Не удалось прочитать сводную таблицу базовой линии. Проверьте файл страницы.")
			return
		}
		if path, err := s.docPath(d); err == nil {
			if info, err := os.Stat(path); err == nil && info.Size() > 1024*1024 {
				p.DocNote = fmt.Sprintf("Полные карточки весят %s.", formatSize(info.Size()))
			}
		}
		p.Catalog = s.buildCatalog(b, "/g/"+g.ID+"/"+d.ID+"/full")
		s.render(w, r, "baseline", p, http.StatusOK)
	case kindCosts:
		p.Costs = s.costLinks(g, d)
		s.render(w, r, "costs", p, http.StatusOK)
	case kindSquad:
		cards, err := s.squadFor(d)
		if err != nil {
			s.logger.Printf("карточки %s/%s: %v", g.ID, d.ID, err)
			s.renderError(w, r, http.StatusInternalServerError, "Карточки не загружены",
				"Не удалось прочитать файл боевых карточек. Проверьте JSON в конфиге.")
			return
		}
		p.Squad = s.buildSquadView(cards, r.URL.Query().Get("team"),
			r.URL.Query()["inc"], r.URL.Query()["exc"])
		s.render(w, r, "squad", p, http.StatusOK)
	case kindConstructor:
		s.renderConstructor(w, r, g, d, p)
	default:
		path, err := s.docPath(d)
		if err != nil {
			s.logger.Printf("страница %s/%s: %v", g.ID, d.ID, err)
			s.renderError(w, r, http.StatusInternalServerError, "Страница не выгружена",
				"Путь к файлу страницы неверен в конфиге.")
			return
		}
		info, err := os.Stat(path)
		if err != nil {
			s.logger.Printf("страница %s/%s: %v", g.ID, d.ID, err)
			s.renderError(w, r, http.StatusInternalServerError, "Страница не выгружена",
				"Файл этой страницы не найден на сервере.")
			return
		}
		p.DocMeta = s.pageFacts(path, info)
		p.DocHref = "/g/" + g.ID + "/" + d.ID + "/full"
		if info.Size() > 1024*1024 {
			p.DocNote = fmt.Sprintf("Страница весит %s — на мобильном интернете откроется не сразу.",
				formatSize(info.Size()))
		}
		s.render(w, r, "docpage", p, http.StatusOK)
	}
}

func (s *Server) renderCostDoc(w http.ResponseWriter, r *http.Request, g *Group, parent *Doc, c *CostDoc) {
	path, err := s.costPath(c)
	if err != nil {
		s.logger.Printf("кост %s/%s: %v", g.ID, c.ID, err)
		s.renderError(w, r, http.StatusInternalServerError, "Страница не выгружена",
			"Путь к файлу страницы неверен в конфиге.")
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		s.logger.Printf("кост %s/%s: %v", g.ID, c.ID, err)
		s.renderError(w, r, http.StatusInternalServerError, "Страница не выгружена",
			"Файл этой страницы не найден на сервере.")
		return
	}

	p := s.basePage()
	p.Nav = true
	p.Group = g
	p.TabID = parent.ID
	p.Tabs = s.tabs(g, parent.ID)
	p.GroupMeta = s.groupMetaFull(g)
	p.Title = c.DocTitle() + " — " + g.Name + " — " + s.cfg.Site.Title
	p.Description = "Лучший состав каждого отряда на этом уровне инвестиций."
	p.Crumbs = []crumb{
		{Name: "Группы", Href: "/"},
		{Name: g.Name, Href: "/g/" + g.ID},
		{Name: parent.Title, Href: "/g/" + g.ID + "/" + parent.ID},
		{Name: c.DocTitle()},
	}
	p.Doc = &Doc{ID: c.ID, Title: c.DocTitle(), Kind: kindPage, File: c.File,
		Lead: p.Description}
	p.DocMeta = s.pageFacts(path, info)
	p.DocHref = "/g/" + g.ID + "/" + c.ID + "/full"
	if info.Size() > 1024*1024 {
		p.DocNote = fmt.Sprintf("Страница весит %s — на мобильном интернете откроется не сразу.",
			formatSize(info.Size()))
	}
	s.render(w, r, "docpage", p, http.StatusOK)
}

func (s *Server) handleFull(w http.ResponseWriter, r *http.Request) {
	g := s.cfg.Group(r.PathValue("group"))
	if g == nil {
		s.renderError(w, r, http.StatusNotFound, "Группа не найдена", "Такой группы отрядов нет.")
		return
	}
	id := r.PathValue("doc")
	if d := g.Doc(id); d != nil {
		if d.Status != statusActive {
			s.renderError(w, r, http.StatusNotFound, "Раздел готовится",
				"Эта страница пока недоступна. Откройте раздел группы.")
			return
		}
		if d.Kind == kindCosts {
			s.renderError(w, r, http.StatusNotFound, "Страница не найдена",
				"Для этой страницы нет единого файла — откройте один из костов.")
			return
		}
		if d.Kind == kindSquad {
			s.renderError(w, r, http.StatusNotFound, "Отдельного файла нет",
				"Боевая карточка уже собрана на странице раздела; открывать её целиком не нужно.")
			return
		}
		if d.Kind == kindConstructor {
			s.renderError(w, r, http.StatusNotFound, "Отдельного файла нет",
				"Конструктор собирает карточку на странице раздела.")
			return
		}
		path, err := s.docPath(d)
		if err != nil {
			s.renderError(w, r, http.StatusInternalServerError, "Страница не выгружена",
				"Путь к файлу страницы неверен в конфиге.")
			return
		}
		s.serveDocument(w, r, "/g/"+g.ID+"/"+d.ID, g.Name+" · "+d.Title, d.Title, path)
		return
	}
	if _, c := s.findCost(g, id); c != nil {
		path, err := s.costPath(c)
		if err != nil {
			s.renderError(w, r, http.StatusInternalServerError, "Страница не выгружена",
				"Путь к файлу страницы неверен в конфиге.")
			return
		}
		s.serveDocument(w, r, "/g/"+g.ID+"/"+c.ID, g.Name+" · "+c.DocTitle(), c.DocTitle(), path)
		return
	}
	s.renderError(w, r, http.StatusNotFound, "Страница не найдена",
		"В этой группе нет такой страницы.")
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	type docHealth struct {
		Group     string `json:"group"`
		Doc       string `json:"doc"`
		Kind      string `json:"kind"`
		Available bool   `json:"available"`
	}
	status := "ok"
	var docs []docHealth
	for gi := range s.cfg.Groups {
		g := &s.cfg.Groups[gi]
		if g.Status != statusActive {
			continue
		}
		for _, d := range g.Docs {
			dh := docHealth{Group: g.ID, Doc: d.ID, Kind: d.Kind}
			if d.Kind == kindCosts {
				for _, c := range d.Costs {
					available := s.costAvailable(c)
					if !available {
						status = "degraded"
					}
					docs = append(docs, docHealth{Group: g.ID, Doc: c.ID, Kind: kindCosts,
						Available: available})
				}
				if len(d.Costs) == 0 {
					docs = append(docs, docHealth{Group: g.ID, Doc: d.ID, Kind: kindCosts, Available: true})
				}
				continue
			}
			dh.Available = s.docAvailable(d)
			if !dh.Available {
				status = "degraded"
			}
			docs = append(docs, dh)
		}
	}
	resp := map[string]any{
		"status": status,
		"groups": len(s.cfg.Groups),
		"docs":   docs,
		"uptime": time.Since(s.started).Round(time.Second).String(),
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(resp)
}

func (s *Server) tabs(g *Group, active string) []tab {
	var out []tab
	for _, d := range g.Docs {
		t := tab{
			ID:     d.ID,
			Title:  d.Title,
			Href:   "/g/" + g.ID + "/" + d.ID,
			Active: d.ID == active,
			Status: d.Status,
		}
		if d.Kind == kindCosts {
			t.Missing = d.Status != statusActive || len(d.Costs) == 0
		} else {
			t.Missing = !s.docAvailable(d)
		}
		out = append(out, t)
	}
	return out
}

func (s *Server) findCost(g *Group, id string) (*Doc, *CostDoc) {
	for _, d := range g.Docs {
		if d.Kind != kindCosts {
			continue
		}
		for _, c := range d.Costs {
			if c.ID == id {
				return d, c
			}
		}
	}
	return nil, nil
}

func (s *Server) buildCatalog(b *Baseline, fullHref string) *catalog {
	c := &catalog{Count: b.Count, FullHref: fullHref}
	for _, dd := range b.DDs {
		d := ddVM{Name: dd.Name, Total: len(dd.Teams)}
		d.CountLabel = fmt.Sprintf("%d %s", d.Total, plural(d.Total, "отряд", "отряда", "отрядов"))
		for _, t := range dd.Teams {
			d.Teams = append(d.Teams, teamVM{
				Label: t.Label,
				Chars: strings.Join(t.Chars, "|"),
				DPS:   formatNum(t.DPS),
				Rot:   t.Rot,
				Bar:   fmt.Sprintf("%.1f", t.Bar*100),
			})
		}
		c.DDs = append(c.DDs, d)
	}
	chars := make([]charJSON, 0, len(b.Chars))
	for _, ch := range b.Chars {
		chars = append(chars, charJSON{Name: ch.Name, Count: ch.Count})
	}
	if data, err := json.Marshal(chars); err == nil {
		c.CharsJSON = template.JS(data)
	}
	return c
}

func (s *Server) pageFacts(path string, info os.FileInfo) []fact {
	facts := []fact{}
	head := make([]byte, 0)
	if f, err := os.Open(path); err == nil {
		defer f.Close()
		data, _ := io.ReadAll(io.LimitReader(f, 64*1024))
		head = data
	}
	text := string(head)
	if m := teamsCountRe.FindStringSubmatch(text); m != nil {
		facts = append(facts, fact{Name: "Отряды", Value: m[1]})
	}
	if m := rostersRe.FindStringSubmatch(text); m != nil {
		facts = append(facts, fact{Name: "Ростеры", Value: m[1]})
	}
	if m := maxCostRe.FindStringSubmatch(text); m != nil {
		facts = append(facts, fact{Name: "Кост", Value: "до " + m[1]})
	}
	facts = append(facts,
		fact{Name: "Размер", Value: formatSize(info.Size())},
		fact{Name: "Обновлена", Value: formatTime(info.ModTime())},
	)
	return facts
}

func (s *Server) costLinks(g *Group, d *Doc) []costLink {
	out := make([]costLink, 0, len(d.Costs))
	for _, c := range d.Costs {
		link := costLink{Cost: c.Cost, Href: "/g/" + g.ID + "/" + c.ID}
		if path, err := s.costPath(c); err == nil {
			if info, err := os.Stat(path); err == nil {
				link.Meta = formatSize(info.Size()) + " · " + formatTime(info.ModTime())
			}
		}
		out = append(out, link)
	}
	return out
}
