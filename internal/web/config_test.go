package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTempConfig(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "content.json")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadConfigRejectsUnknownField(t *testing.T) {
	path := writeTempConfig(t, `{"site":{"title":"x"},"groups":[],"unknown":true}`)
	if _, err := LoadConfig(path); err == nil {
		t.Fatal("ожидалась ошибка о неизвестном поле")
	}
}

func TestConfigValidate(t *testing.T) {
	base := func() *Config {
		return &Config{
			Site: Site{Title: "Сайт", Tagline: "Описание"},
			Groups: []Group{{
				ID: "stellar", Name: "Звёздные", Title: "Звёздные отряды",
				Status: statusActive,
				Docs:   []*Doc{{ID: "baseline", Title: "База", Kind: kindBaseline, File: "a.html"}},
			}},
		}
	}
	if err := base().Validate(); err != nil {
		t.Fatalf("валидный конфиг отвергнут: %v", err)
	}
	squadCfg := base()
	squadCfg.Groups[0].Docs[0].Kind = kindSquad
	squadCfg.Groups[0].Docs[0].File = "combat.json"
	if err := squadCfg.Validate(); err != nil {
		t.Fatalf("валидный конфиг с squad отвергнут: %v", err)
	}
	constructorCfg := base()
	constructorCfg.Groups[0].Docs[0].Kind = kindConstructor
	constructorCfg.Groups[0].Docs[0].File = ""
	if err := constructorCfg.Validate(); err != nil {
		t.Fatalf("валидный конфиг с constructor отвергнут: %v", err)
	}
	soonCfg := base()
	soonCfg.Groups[0].Docs[0].Kind = kindPage
	soonCfg.Groups[0].Docs[0].Status = statusSoon
	soonCfg.Groups[0].Docs[0].File = ""
	if err := soonCfg.Validate(); err != nil {
		t.Fatalf("конфиг с готовящейся страницей без файла отвергнут: %v", err)
	}

	cases := map[string]func(*Config){
		"пустой title":       func(c *Config) { c.Site.Title = "" },
		"плохой id":          func(c *Config) { c.Groups[0].ID = "Звёздные" },
		"неизвестный статус": func(c *Config) { c.Groups[0].Status = "later" },
		"статус страницы":    func(c *Config) { c.Groups[0].Docs[0].Status = "later" },
		"дубль группы":       func(c *Config) { c.Groups = append(c.Groups, c.Groups[0]) },
		"нет файла":          func(c *Config) { c.Groups[0].Docs[0].File = "" },
		"нет файла squad":    func(c *Config) { c.Groups[0].Docs[0].Kind = kindSquad; c.Groups[0].Docs[0].File = "" },
		"неизвестный kind":   func(c *Config) { c.Groups[0].Docs[0].Kind = "cards" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			c := base()
			mutate(c)
			if err := c.Validate(); err == nil {
				t.Errorf("конфиг прошёл проверку, но не должен")
			}
		})
	}
}

func TestConfigDefaults(t *testing.T) {
	path := writeTempConfig(t, `{
		"site": {"title": "Сайт"},
		"groups": [{"id": "stellar", "name": "Звёздные", "title": "Звёздные",
			"docs": [{"id": "baseline", "title": "База", "file": "a.html"}]}]
	}`)
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Groups[0].Status != statusActive {
		t.Errorf("status по умолчанию = %q", cfg.Groups[0].Status)
	}
	if cfg.Groups[0].Docs[0].Kind != kindPage {
		t.Errorf("kind по умолчанию = %q", cfg.Groups[0].Docs[0].Kind)
	}
	if cfg.Groups[0].Docs[0].Status != statusActive {
		t.Errorf("status страницы по умолчанию = %q", cfg.Groups[0].Docs[0].Status)
	}
}

func TestResolveFile(t *testing.T) {
	root := t.TempDir()
	if _, err := resolveFile(root, "../secret.html"); err == nil {
		t.Fatal("выход за каталог не отловлен")
	}
	if _, err := resolveFile(root, "a/../../secret.html"); err == nil {
		t.Fatal("выход через a/.. не отловлен")
	}
	got, err := resolveFile(root, "страница.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, root) {
		t.Errorf("путь %q вне %q", got, root)
	}
}

func TestCostFromName(t *testing.T) {
	cases := map[string]int{
		"инвест-5.html":  5,
		"инвест-12.html": 12,
	}
	for name, want := range cases {
		got, ok := costFromName(name)
		if !ok || got != want {
			t.Errorf("costFromName(%q) = %d, %v; want %d", name, got, ok, want)
		}
	}
	if _, ok := costFromName("инвест.html"); ok {
		t.Error("имя без номера коста распознано")
	}
}
