// Package web — сервер сайта отрядов: раздаёт готовые страницы расчётов
// из основного проекта и надстраивает над ними навигацию, фильтры и
// всплывающие списки отрядов одного ДД.
package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Site — общие тексты сайта.
type Site struct {
	Title   string `json:"title"`
	Tagline string `json:"tagline"`
	// Worker — адрес HTTP-микросервиса конструктора (gi_damage).
	Worker string `json:"worker"`
}

// Config — описание групп отрядов и их страниц.
type Config struct {
	Site   Site    `json:"site"`
	Groups []Group `json:"groups"`
}

// Group — группа отрядов: звёздные, лунные, будущие.
type Group struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	Status  string `json:"status"` // active | soon | planned
	Note    string `json:"note"`
	Docs    []*Doc `json:"docs"`
}

// Doc — страница группы: базовая линия, ростеры, инвест, кост.
type Doc struct {
	ID     string     `json:"id"`
	Title  string     `json:"title"`
	Kind   string     `json:"kind"`   // baseline | page | costs | squad | constructor
	Status string     `json:"status"` // active | soon | planned
	File   string     `json:"file"`
	Glob   string     `json:"glob"`
	Lead   string     `json:"lead"`
	Costs  []*CostDoc `json:"costs"`
}

// CostDoc — страница «отряды на N кост». ID собирается из номера коста.
type CostDoc struct {
	Cost  int    `json:"cost"`
	File  string `json:"file"`
	Title string `json:"title"`
	ID    string `json:"-"`
}

const (
	kindBaseline = "baseline"
	kindPage     = "page"
	kindCosts    = "costs"
	// kindSquad — боевая карточка отряда: один отряд крупно, из JSON,
	// который готовит основной проект (scripts.render_combat_cards).
	kindSquad = "squad"
	// kindConstructor — конструктор отряда: опции берутся у Python-воркера,
	// карточка собирается им же по выбранным оружию/сетам/созвездиям.
	kindConstructor = "constructor"

	statusActive  = "active"
	statusSoon    = "soon"
	statusPlanned = "planned"
)

var (
	slugRe    = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	costNumRe = regexp.MustCompile(`(\d+)`)
)

// LoadConfig читает content.json.
func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("конфиг %s: %w", path, err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var cfg Config
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("конфиг %s: %w", path, err)
	}
	cfg.normalize()
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("конфиг %s: %w", path, err)
	}
	return &cfg, nil
}

func (c *Config) normalize() {
	c.Site.Title = strings.TrimSpace(c.Site.Title)
	c.Site.Tagline = strings.TrimSpace(c.Site.Tagline)
	c.Site.Worker = strings.TrimSpace(c.Site.Worker)
	if env := strings.TrimSpace(os.Getenv("GIWEB_WORKER")); env != "" {
		c.Site.Worker = env
	}
	if c.Site.Worker == "" {
		c.Site.Worker = "http://127.0.0.1:8091"
	}
	for i := range c.Groups {
		g := &c.Groups[i]
		g.ID = strings.TrimSpace(g.ID)
		g.Status = strings.TrimSpace(g.Status)
		if g.Status == "" {
			g.Status = statusActive
		}
		for _, d := range g.Docs {
			d.ID = strings.TrimSpace(d.ID)
			d.Kind = strings.TrimSpace(d.Kind)
			if d.Kind == "" {
				d.Kind = kindPage
			}
			d.Status = strings.TrimSpace(d.Status)
			if d.Status == "" {
				d.Status = statusActive
			}
			d.File = strings.TrimSpace(d.File)
			d.Glob = strings.TrimSpace(d.Glob)
			for _, cost := range d.Costs {
				if cost.Title == "" {
					cost.Title = fmt.Sprintf("Отряды на %d кост", cost.Cost)
				}
			}
		}
	}
}

// Validate проверяет конфиг до запуска сервера.
func (c *Config) Validate() error {
	if c.Site.Title == "" {
		return fmt.Errorf("site.title пуст")
	}
	if len(c.Groups) == 0 {
		return fmt.Errorf("в конфиге нет ни одной группы")
	}
	seenGroups := map[string]bool{}
	for gi := range c.Groups {
		g := &c.Groups[gi]
		if !slugRe.MatchString(g.ID) {
			return fmt.Errorf("группа %q: id должен быть из латиницы, цифр и дефиса", g.ID)
		}
		if seenGroups[g.ID] {
			return fmt.Errorf("группа %q указана дважды", g.ID)
		}
		seenGroups[g.ID] = true
		if g.Name == "" || g.Title == "" {
			return fmt.Errorf("группа %q: name и title обязательны", g.ID)
		}
		switch g.Status {
		case statusActive, statusSoon, statusPlanned:
		default:
			return fmt.Errorf("группа %q: неизвестный status %q", g.ID, g.Status)
		}
		seenDocs := map[string]bool{}
		for _, d := range g.Docs {
			if !slugRe.MatchString(d.ID) {
				return fmt.Errorf("группа %q: id страницы %q должен быть из латиницы, цифр и дефиса", g.ID, d.ID)
			}
			if seenDocs[d.ID] {
				return fmt.Errorf("группа %q: страница %q указана дважды", g.ID, d.ID)
			}
			seenDocs[d.ID] = true
			if d.Status == "" {
				d.Status = statusActive
			}
			if d.Title == "" {
				return fmt.Errorf("группа %q: у страницы %q нет title", g.ID, d.ID)
			}
			switch d.Kind {
			case kindBaseline, kindPage, kindSquad:
				if d.Status == statusActive && d.File == "" {
					return fmt.Errorf("группа %q, страница %q: нужен file", g.ID, d.ID)
				}
			case kindConstructor:
				// Конструктор не читает готовый HTML-файл: данные у воркера.
			case kindCosts:
				if d.Status == statusActive && d.Glob == "" && len(d.Costs) == 0 {
					return fmt.Errorf("группа %q, страница %q: нужен glob или costs", g.ID, d.ID)
				}
			default:
				return fmt.Errorf("группа %q, страница %q: неизвестный kind %q", g.ID, d.ID, d.Kind)
			}
			switch d.Status {
			case statusActive, statusSoon, statusPlanned:
			default:
				return fmt.Errorf("группа %q, страница %q: неизвестный status %q", g.ID, d.ID, d.Status)
			}
			for _, cost := range d.Costs {
				if cost.Cost < 0 {
					return fmt.Errorf("группа %q, страница %q: кост не может быть отрицательным", g.ID, d.ID)
				}
				if cost.File == "" {
					return fmt.Errorf("группа %q, страница %q: у коста %d нет file", g.ID, d.ID, cost.Cost)
				}
			}
		}
	}
	return nil
}

// Group возвращает группу по id.
func (c *Config) Group(id string) *Group {
	for i := range c.Groups {
		if c.Groups[i].ID == id {
			return &c.Groups[i]
		}
	}
	return nil
}

// Doc возвращает страницу группы по id (без страниц коста).
func (g *Group) Doc(id string) *Doc {
	for _, d := range g.Docs {
		if d.ID == id {
			return d
		}
	}
	return nil
}

// DocTitle — заголовок страницы коста.
func (c *CostDoc) DocTitle() string {
	if c.Title != "" {
		return c.Title
	}
	return fmt.Sprintf("Отряды на %d кост", c.Cost)
}

// resolveFile превращает путь из конфига в абсолютный, не выпуская
// относительные пути за каталог контента.
func resolveFile(root, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("пустое имя файла")
	}
	if filepath.IsAbs(name) {
		return filepath.Clean(name), nil
	}
	clean := filepath.Clean(name)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("путь выходит за каталог контента: %s", name)
	}
	return filepath.Join(root, clean), nil
}

// resolveGlob раскрывает шаблон относительно каталога контента.
func resolveGlob(root, pattern string) ([]string, error) {
	if !filepath.IsAbs(pattern) {
		clean := filepath.Clean(pattern)
		if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("шаблон выходит за каталог контента: %s", pattern)
		}
		pattern = filepath.Join(root, clean)
	}
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return nil, fmt.Errorf("шаблон %q: %w", pattern, err)
	}
	sort.Strings(matches)
	return matches, nil
}

// costFromName достаёт номер коста из имени файла «инвест-5.html».
func costFromName(path string) (int, bool) {
	base := filepath.Base(path)
	ext := filepath.Ext(base)
	base = strings.TrimSuffix(base, ext)
	matches := costNumRe.FindStringSubmatch(base)
	if matches == nil {
		return 0, false
	}
	n, err := strconv.Atoi(matches[1])
	if err != nil {
		return 0, false
	}
	return n, true
}
