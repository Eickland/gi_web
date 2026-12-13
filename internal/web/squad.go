package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"math"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

// CombatCards — файл боевых карточек, который готовит основной проект
// (scripts.render_combat_cards): один отряд крупно, четыре персонажа.
type CombatCards struct {
	Title     string        `json:"title"`
	Generated string        `json:"generated"`
	Teams     []*CombatTeam `json:"teams"`
}

// CombatTeam — один отряд в карточке.
type CombatTeam struct {
	ID           string             `json:"id"`
	Name         string             `json:"name"`
	ShortName    string             `json:"short_name"`
	DPS          float64            `json:"dps"`
	DPR          float64            `json:"dpr"`
	RotationTime float64            `json:"rotation_time"`
	Rotation     string             `json:"rotation"`
	DD           string             `json:"dd"`
	Window       string             `json:"window"`
	WindowCommon bool               `json:"window_common"`
	Factions     map[string]int     `json:"factions"`
	Resonances   []string           `json:"resonances"`
	Characters   []*CombatCharacter `json:"characters"`
}

// CombatCharacter — один персонаж в карточке отряда.
type CombatCharacter struct {
	Name          string         `json:"name"`
	Element       string         `json:"element"`
	ElementLabel  string         `json:"element_label"`
	Faction       string         `json:"faction"`
	Role          string         `json:"role"`
	Level         int            `json:"level"`
	Constellation int            `json:"constellation"`
	Weapon        string         `json:"weapon"`
	Refinement    int            `json:"refinement"`
	Artifacts     []string       `json:"artifacts"`
	Portrait      template.URL   `json:"portrait"`
	Initials      string         `json:"initials"`
	Damage        float64        `json:"damage"`
	Share         float64        `json:"share"`
	SharePct      int            `json:"-"`
	Buffs         int            `json:"buffs"`
	BuffList      []string       `json:"buff_list"`
	BuffMore      int            `json:"buff_more"`
	Window        string         `json:"window"`
	WindowTags    []string       `json:"window_tags"`
	Stats         []CombatStat   `json:"stats"`
	AllStats      []CombatStat   `json:"all_stats"`
	Substats      CombatSubstats `json:"substats"`
}

// CombatStat — строка стата: уже отформатированные значения.
type CombatStat struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value string `json:"value"`
	Base  string `json:"base"`
	Delta string `json:"delta"`
	Hint  string `json:"hint"`
}

// CombatSubstats — полезные и «мёртвые» сабстаты артефактов.
type CombatSubstats struct {
	Useful    int             `json:"useful"`
	Total     int             `json:"total"`
	Dead      int             `json:"dead"`
	UsefulPct int             `json:"-"`
	Items     []CombatSubstat `json:"items"`
}

// CombatSubstat — один вид сабстата и число роллов.
type CombatSubstat struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Count  int    `json:"count"`
	Useful bool   `json:"useful"`
}

func (c *CombatCards) normalize() error {
	c.Title = strings.TrimSpace(c.Title)
	if c.Title == "" {
		c.Title = "Боевые карточки отрядов"
	}
	if len(c.Teams) == 0 {
		return fmt.Errorf("нет ни одного отряда")
	}
	seen := map[string]bool{}
	for i, team := range c.Teams {
		team.ID = strings.TrimSpace(team.ID)
		if team.ID == "" {
			team.ID = fmt.Sprintf("team-%d", i+1)
		}
		if seen[team.ID] {
			return fmt.Errorf("отряд %q указан дважды", team.ID)
		}
		seen[team.ID] = true
		if strings.TrimSpace(team.Name) == "" {
			return fmt.Errorf("у отряда %q нет name", team.ID)
		}
		if len(team.Characters) == 0 {
			return fmt.Errorf("в отряде %q нет персонажей", team.ID)
		}
		for _, ch := range team.Characters {
			if ch.Name == "" {
				return fmt.Errorf("в отряде %q есть персонаж без имени", team.ID)
			}
			normalizeCombatCharacter(ch)
		}
	}
	return nil
}

func normalizeCombatCharacter(ch *CombatCharacter) {
	if ch.Share > 0 && ch.Share <= 1 {
		ch.SharePct = int(math.Round(ch.Share * 100))
	}
	if ch.Substats.Total > 0 {
		ch.Substats.UsefulPct = int(math.Round(
			float64(ch.Substats.Useful) / float64(ch.Substats.Total) * 100))
	}
	if ch.Initials == "" {
		runes := []rune(ch.Name)
		if len(runes) > 2 {
			runes = runes[:2]
		}
		ch.Initials = string(runes)
	}
}

// squadCache читает JSON один раз на версию файла (mtime + размер).
type squadCache struct {
	mu      sync.Mutex
	entries map[string]*squadEntry
}

type squadEntry struct {
	mod   time.Time
	size  int64
	cards *CombatCards
	err   error
}

func (c *squadCache) get(path string) (*CombatCards, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.entries[path]; ok && e.mod.Equal(info.ModTime()) && e.size == info.Size() {
		return e.cards, e.err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	cards, parseErr := loadCombatCards(data)
	c.entries[path] = &squadEntry{mod: info.ModTime(), size: info.Size(), cards: cards, err: parseErr}
	return cards, parseErr
}

func loadCombatCards(data []byte) (*CombatCards, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var cards CombatCards
	if err := dec.Decode(&cards); err != nil {
		return nil, fmt.Errorf("JSON карточек: %w", err)
	}
	if err := cards.normalize(); err != nil {
		return nil, fmt.Errorf("JSON карточек: %w", err)
	}
	return &cards, nil
}

// squadView — то, что уходит в шаблон: список отрядов для выбора и выбранный.
type squadView struct {
	Title      string
	Generated  string
	CountLabel string
	Teams      []squadOption
	Selected   *CombatTeam
	Inc        []string
	Exc        []string
	CharsJSON  template.JS
	Filtered   int
	Total      int
	HasFilter  bool
}

type squadOption struct {
	ID       string
	Name     string
	Chars    string
	Selected bool
	Match    bool
}

func (s *Server) squadFor(d *Doc) (*CombatCards, error) {
	path, err := s.docPath(d)
	if err != nil {
		return nil, err
	}
	return s.squads.get(path)
}

func cleanFilterNames(values []string, known map[string]int) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] || known[value] == 0 {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func combatTeamChars(team *CombatTeam) (string, map[string]bool) {
	names := make([]string, 0, len(team.Characters))
	set := map[string]bool{}
	for _, character := range team.Characters {
		if set[character.Name] {
			continue
		}
		set[character.Name] = true
		names = append(names, character.Name)
	}
	return strings.Join(names, "|"), set
}

func (s *Server) buildSquadView(cards *CombatCards, want string, inc, exc []string) *squadView {
	// Сначала считаем персонажей по всем отрядам: это и данные для чипов,
	// и список известных имён (неизвестные фильтры молча игнорируем, как
	// фильтр базовой линии).
	counts := map[string]int{}
	for _, team := range cards.Teams {
		_, set := combatTeamChars(team)
		for name := range set {
			counts[name]++
		}
	}
	inc = cleanFilterNames(inc, counts)
	exc = cleanFilterNames(exc, counts)

	v := &squadView{
		Title:     cards.Title,
		Generated: formatGenerated(cards.Generated),
		Inc:       inc,
		Exc:       exc,
		Total:     len(cards.Teams),
		HasFilter: len(inc) > 0 || len(exc) > 0,
	}
	v.CountLabel = fmt.Sprintf("%d %s", len(cards.Teams),
		plural(len(cards.Teams), "отряд", "отряда", "отрядов"))

	var selected *CombatTeam
	visible := make([]*CombatTeam, 0, len(cards.Teams))
	for _, team := range cards.Teams {
		chars, set := combatTeamChars(team)
		ok := true
		for _, name := range inc {
			if !set[name] {
				ok = false
				break
			}
		}
		if ok {
			for _, name := range exc {
				if set[name] {
					ok = false
					break
				}
			}
		}
		if ok {
			visible = append(visible, team)
		}
		label := strings.TrimSpace(team.ShortName)
		if label == "" {
			label = team.Name
		}
		v.Teams = append(v.Teams, squadOption{
			ID:    team.ID,
			Name:  label,
			Chars: chars,
			Match: ok,
		})
	}
	v.Filtered = len(visible)
	if v.HasFilter {
		v.CountLabel = fmt.Sprintf("Показано %d из %d", len(visible), len(cards.Teams))
	}

	for _, team := range visible {
		if team.ID == want {
			selected = team
			break
		}
	}
	if selected == nil && len(visible) > 0 {
		selected = visible[0]
	}
	v.Selected = selected
	for i := range v.Teams {
		v.Teams[i].Selected = selected != nil && v.Teams[i].ID == selected.ID
	}

	// Персонажи и число отрядов с ними — для чипов фильтра.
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
		v.CharsJSON = template.JS(data)
	}
	return v
}

func formatGenerated(iso string) string {
	if strings.TrimSpace(iso) == "" {
		return ""
	}
	t, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return iso
	}
	return t.Format("02.01.2006, 15:04")
}
