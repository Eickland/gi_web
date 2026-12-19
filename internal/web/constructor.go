package web

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// constructorClient — клиент Python-микросервиса конструктора.
type constructorClient struct {
	base *url.URL
	http *http.Client
}

func newConstructorClient(raw string) *constructorClient {
	raw = strings.TrimSpace(raw)
	base, err := url.Parse(raw)
	if err != nil || base.Scheme == "" || base.Host == "" {
		base, _ = url.Parse("http://127.0.0.1:8091")
	}
	return &constructorClient{
		base: base,
		http: &http.Client{Timeout: 15 * time.Second},
	}
}

func (c *constructorClient) endpoint(path string, query url.Values) string {
	u := *c.base
	u.Path = strings.TrimRight(u.Path, "/") + path
	u.RawQuery = query.Encode()
	return u.String()
}

func (c *constructorClient) decodeError(resp *http.Response) error {
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	var payload struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(data, &payload) == nil && payload.Error != "" {
		return fmt.Errorf("%s", payload.Error)
	}
	text := strings.TrimSpace(string(data))
	if text == "" {
		text = resp.Status
	}
	return fmt.Errorf("%s", text)
}

func (c *constructorClient) get(ctx context.Context, path string, query url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint(path, query), nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("воркер конструктора: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return c.decodeError(resp)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(out)
}

func (c *constructorClient) post(ctx context.Context, path string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.endpoint(path, nil), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("воркер конструктора: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return c.decodeError(resp)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(out)
}

// ---- данные воркера -------------------------------------------------------- //

type ConstructorCatalog struct {
	Teams []ConstructorTeamLink `json:"teams"`
}

type ConstructorTeamLink struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	ShortName  string   `json:"short_name"`
	Characters []string `json:"characters"`
}

type ConstructorTeam struct {
	ID         string                  `json:"id"`
	Name       string                  `json:"name"`
	Characters []*ConstructorCharacter `json:"characters"`
}

type ConstructorCharacter struct {
	ID           string               `json:"id"`
	Name         string               `json:"name"`
	Element      string               `json:"element"`
	ElementLabel string               `json:"element_label"`
	Options      ConstructorOptions   `json:"options"`
	Selected     ConstructorSelection `json:"selected"`
}

type ConstructorOptions struct {
	Constellations []ConstructorOption `json:"constellations"`
	Weapons        []ConstructorOption `json:"weapons"`
	Artifacts      []ConstructorOption `json:"artifacts"`
	Presets        []ConstructorOption `json:"presets"`
}

type ConstructorOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Selected    bool   `json:"-"`
}

type ConstructorSelection struct {
	Constellation string `json:"constellation"`
	Weapon        string `json:"weapon"`
	Artifacts     string `json:"artifacts"`
	Preset        string `json:"preset"`
}

type constructorCharacterRequest struct {
	Constellation string `json:"constellation"`
	Weapon        string `json:"weapon"`
	Artifacts     string `json:"artifacts"`
	Preset        string `json:"preset"`
}

type constructorRequest struct {
	Team       string                                 `json:"team"`
	Characters map[string]constructorCharacterRequest `json:"characters"`
}

type constructorResult struct {
	Summary  *ConstructorSummary `json:"summary"`
	Card     *CombatTeam         `json:"card"`
	Warnings []string            `json:"warnings"`
}

// ConstructorSummary — краткая («обычная») карточка для конструктора.
type ConstructorSummary struct {
	Name         string                     `json:"name"`
	DPS          float64                    `json:"dps"`
	DPR          float64                    `json:"dpr"`
	RotationTime float64                    `json:"rotation_time"`
	Rotation     string                     `json:"rotation"`
	Characters   []*ConstructorSummaryChar  `json:"characters"`
	TopSources   []ConstructorSummarySource `json:"top_sources"`
}

type ConstructorSummaryChar struct {
	Name          string         `json:"name"`
	Element       string         `json:"element"`
	ElementLabel  string         `json:"element_label"`
	Initials      string         `json:"initials"`
	Constellation int            `json:"constellation"`
	Weapon        string         `json:"weapon"`
	Refinement    int            `json:"refinement"`
	WeaponIcon    template.URL   `json:"weapon_icon"`
	Artifacts     []string       `json:"artifacts"`
	ArtifactIcons []template.URL `json:"artifact_icons"`
	Portrait      template.URL   `json:"portrait"`
	Damage        float64        `json:"damage"`
	Share         float64        `json:"share"`
	Time          float64        `json:"time"`
}

type ConstructorSummarySource struct {
	Name   string  `json:"name"`
	Damage float64 `json:"damage"`
}

// ---- страница -------------------------------------------------------------- //

type constructorView struct {
	Teams        []ConstructorTeamLink
	SelectedTeam string
	CountLabel   string
	Team         *ConstructorTeam
	Summary      *ConstructorSummary
	Card         *CombatTeam
	Warnings     []string
	Error        string
	CharsJSON    template.JS
}

func (c *constructorClient) catalog(ctx context.Context) (*ConstructorCatalog, error) {
	var out ConstructorCatalog
	if err := c.get(ctx, "/catalog", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *constructorClient) team(ctx context.Context, id string) (*ConstructorTeam, error) {
	var out ConstructorTeam
	query := url.Values{"team": {id}}
	if err := c.get(ctx, "/catalog", query, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *constructorClient) card(ctx context.Context, request constructorRequest) (*constructorResult, error) {
	var out constructorResult
	if err := c.post(ctx, "/card", request, &out); err != nil {
		return nil, err
	}
	if out.Card != nil {
		for _, ch := range out.Card.Characters {
			normalizeCombatCharacter(ch)
		}
	}
	return &out, nil
}

func (s *Server) renderConstructor(w http.ResponseWriter, r *http.Request, g *Group, d *Doc, p *page) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	catalog, err := s.constructor.catalog(ctx)
	if err != nil {
		s.logger.Printf("конструктор %s/%s: каталог: %v", g.ID, d.ID, err)
		s.renderError(w, r, http.StatusBadGateway, "Конструктор недоступен",
			"Python-воркер конструктора не ответил. Запустите scripts.constructor_server.")
		return
	}
	if len(catalog.Teams) == 0 {
		s.renderError(w, r, http.StatusServiceUnavailable, "Нет отрядов",
			"Воркер конструктора не нашёл ни одного посчитанного отряда.")
		return
	}

	teamID := strings.TrimSpace(r.URL.Query().Get("team"))
	if teamID == "" {
		teamID = catalog.Teams[0].ID
	}
	team, err := s.constructor.team(ctx, teamID)
	if err != nil {
		s.logger.Printf("конструктор %s/%s: отряд %s: %v", g.ID, d.ID, teamID, err)
		s.renderError(w, r, http.StatusBadGateway, "Отряд не загружен",
			"Воркер конструктора не отдал опции отряда.")
		return
	}

	request := constructorRequestFor(team, r.URL.Query(), r.URL.Query().Get("old_team"))
	applyConstructorSelection(team, request)

	view := &constructorView{
		Teams:        catalog.Teams,
		SelectedTeam: team.ID,
		CountLabel: fmt.Sprintf("%d %s", len(catalog.Teams),
			plural(len(catalog.Teams), "отряд", "отряда", "отрядов")),
		Team:      team,
		CharsJSON: constructorCharsJSON(catalog.Teams),
	}
	if result, err := s.constructor.card(ctx, request); err != nil {
		s.logger.Printf("конструктор %s/%s: карточка: %v", g.ID, d.ID, err)
		view.Error = err.Error()
	} else {
		view.Summary = result.Summary
		view.Card = result.Card
		view.Warnings = result.Warnings
	}
	p.Constructor = view
	s.render(w, r, "constructor", p, http.StatusOK)
}

func constructorRequestFor(team *ConstructorTeam, query url.Values, oldTeam string) constructorRequest {
	request := constructorRequest{
		Team:       team.ID,
		Characters: make(map[string]constructorCharacterRequest, len(team.Characters)),
	}
	sameTeam := oldTeam == "" || oldTeam == team.ID
	for _, ch := range team.Characters {
		selected := ch.Selected
		if sameTeam {
			if value := query.Get("c_" + ch.ID); value != "" {
				selected.Constellation = value
			}
			if value := query.Get("w_" + ch.ID); value != "" {
				selected.Weapon = value
			}
			if value := query.Get("a_" + ch.ID); value != "" {
				selected.Artifacts = value
			}
			if value := query.Get("p_" + ch.ID); value != "" {
				selected.Preset = value
			}
		}
		request.Characters[ch.ID] = constructorCharacterRequest{
			Constellation: selected.Constellation,
			Weapon:        selected.Weapon,
			Artifacts:     selected.Artifacts,
			Preset:        selected.Preset,
		}
	}
	return request
}

func applyConstructorSelection(team *ConstructorTeam, request constructorRequest) {
	for _, ch := range team.Characters {
		selected := request.Characters[ch.ID]
		ch.Selected = ConstructorSelection{
			Constellation: selected.Constellation,
			Weapon:        selected.Weapon,
			Artifacts:     selected.Artifacts,
			Preset:        selected.Preset,
		}
		markSelected(ch.Options.Constellations, selected.Constellation)
		markSelected(ch.Options.Weapons, selected.Weapon)
		markSelected(ch.Options.Artifacts, selected.Artifacts)
		markSelected(ch.Options.Presets, selected.Preset)
	}
}

func markSelected(options []ConstructorOption, selected string) {
	for i := range options {
		options[i].Selected = options[i].ID == selected
	}
}

func constructorCharsJSON(teams []ConstructorTeamLink) template.JS {
	counts := map[string]int{}
	for _, team := range teams {
		seen := map[string]bool{}
		for _, name := range team.Characters {
			if seen[name] {
				continue
			}
			seen[name] = true
			counts[name]++
		}
	}
	chars := make([]charJSON, 0, len(counts))
	for name, count := range counts {
		chars = append(chars, charJSON{Name: name, Count: count})
	}
	sort.Slice(chars, func(i, j int) bool {
		if chars[i].Count != chars[j].Count {
			return chars[i].Count > chars[j].Count
		}
		return chars[i].Name < chars[j].Name
	})
	if data, err := json.Marshal(chars); err == nil {
		return template.JS(data)
	}
	return ""
}
