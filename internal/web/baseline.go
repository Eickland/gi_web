package web

import (
	"errors"
	"fmt"
	"html"
	"regexp"
	"sort"
	"strings"
)

// Baseline — сводная таблица страницы «Отряды на базовой линии»:
// пары «ДД → отряды» с DPS и ротацией.
type Baseline struct {
	DDs   []DD
	Chars []CharCount
	Count int
	Best  int
}

// DD — группа отрядов одного ДД.
type DD struct {
	Name  string
	Teams []Team
}

// Team — одна строка сводки.
type Team struct {
	Label string
	Chars []string
	DPS   int
	Rot   string
	// Bar — ширина полоски DPS в долях единицы: 0.933.
	Bar float64
}

// CharCount — сколько отрядов содержат персонажа.
type CharCount struct {
	Name  string
	Count int
}

var (
	summaryTableRe = regexp.MustCompile(`(?is)<table[^>]*class=["']summary["'][^>]*>(.*?)</table>`)
	rowRe          = regexp.MustCompile(`(?is)<tr[^>]*>(.*?)</tr>`)
	groupCellRe    = regexp.MustCompile(`(?is)^\s*<td[^>]*class=["']g["'][^>]*>(.*?)</td>\s*$`)
	teamCellsRe    = regexp.MustCompile(`(?is)^\s*<td>(.*?)</td>\s*<td[^>]*class=["']bar["'][^>]*>.*?</td>\s*<td[^>]*class=["']dps["'][^>]*>(.*?)</td>\s*<td[^>]*class=["']t["'][^>]*>(.*?)</td>\s*$`)
	tagRe          = regexp.MustCompile(`<[^>]*>`)
	constRe        = regexp.MustCompile(`(?i)^c[0-6]r[0-5]\s+`)
	digitsRe       = regexp.MustCompile(`[^0-9]`)
)

// ParseBaseline разбирает сводную таблицу из готовой HTML-страницы.
func ParseBaseline(data []byte) (*Baseline, error) {
	table := summaryTableRe.FindSubmatch(data)
	if table == nil {
		return nil, errors.New("таблица сводки не найдена: разметка страницы изменилась")
	}
	rows := rowRe.FindAllSubmatch(table[1], -1)
	if len(rows) == 0 {
		return nil, errors.New("таблица сводки пуста")
	}

	b := &Baseline{}
	cur := -1
	chars := map[string]int{}

	for _, row := range rows {
		htmlRow := string(row[1])
		if strings.Contains(htmlRow, "<th") {
			continue
		}
		if m := groupCellRe.FindStringSubmatch(htmlRow); m != nil {
			name := cleanText(m[1])
			if name == "" {
				continue
			}
			b.DDs = append(b.DDs, DD{Name: name})
			cur = len(b.DDs) - 1
			continue
		}
		m := teamCellsRe.FindStringSubmatch(htmlRow)
		if m == nil {
			continue
		}
		if cur < 0 {
			return nil, errors.New("строка отряда встретилась до заголовка ДД")
		}
		label := cleanText(m[1])
		dps := parseInt(m[2])
		if label == "" || dps <= 0 {
			continue
		}
		team := Team{
			Label: label,
			Chars: parseChars(label),
			DPS:   dps,
			Rot:   cleanText(m[3]),
		}
		for _, name := range team.Chars {
			chars[name]++
		}
		b.DDs[cur].Teams = append(b.DDs[cur].Teams, team)
		b.Count++
		if dps > b.Best {
			b.Best = dps
		}
	}

	if b.Count == 0 {
		return nil, errors.New("в таблице сводки нет отрядов")
	}
	kept := b.DDs[:0]
	for _, dd := range b.DDs {
		if len(dd.Teams) > 0 {
			kept = append(kept, dd)
		}
	}
	b.DDs = kept
	for di := range b.DDs {
		for ti := range b.DDs[di].Teams {
			t := &b.DDs[di].Teams[ti]
			t.Bar = float64(t.DPS) / float64(b.Best)
		}
	}
	for name, n := range chars {
		b.Chars = append(b.Chars, CharCount{Name: name, Count: n})
	}
	sort.Slice(b.Chars, func(i, j int) bool {
		if b.Chars[i].Count == b.Chars[j].Count {
			return b.Chars[i].Name < b.Chars[j].Name
		}
		return b.Chars[i].Count > b.Chars[j].Count
	})
	return b, nil
}

func parseChars(label string) []string {
	seen := map[string]bool{}
	var out []string
	for _, part := range strings.Split(label, ",") {
		name := strings.TrimSpace(constRe.ReplaceAllString(strings.TrimSpace(part), ""))
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

func cleanText(s string) string {
	s = tagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	return strings.Join(strings.Fields(s), " ")
}

func parseInt(s string) int {
	s = digitsRe.ReplaceAllString(s, "")
	if s == "" {
		return 0
	}
	n := 0
	for _, r := range s {
		n = n*10 + int(r-'0')
		if n > 1<<31 {
			return 0
		}
	}
	return n
}

// meta возвращает строку «72 отряда · 8 ДД» для карточки группы.
func (b *Baseline) meta() string {
	return fmt.Sprintf("%d %s · %d ДД", b.Count, plural(b.Count, "отряд", "отряда", "отрядов"), len(b.DDs))
}
