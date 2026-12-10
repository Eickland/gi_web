package web

import (
	"os"
	"testing"
)

func TestParseBaseline(t *testing.T) {
	data, err := os.ReadFile("testdata/baseline.html")
	if err != nil {
		t.Fatal(err)
	}
	b, err := ParseBaseline(data)
	if err != nil {
		t.Fatalf("ParseBaseline: %v", err)
	}
	if b.Count != 32 {
		t.Errorf("Count = %d, want 32", b.Count)
	}
	if len(b.DDs) != 3 {
		t.Fatalf("len(DDs) = %d, want 3", len(b.DDs))
	}
	if b.DDs[0].Name != "Сандроне" || b.DDs[1].Name != "Сайно" || b.DDs[2].Name != "Митя (ДД)" {
		t.Errorf("DDs = %q, %q, %q", b.DDs[0].Name, b.DDs[1].Name, b.DDs[2].Name)
	}

	first := b.DDs[0].Teams[0]
	if first.DPS != 249743 {
		t.Errorf("первый DPS = %d, want 249743", first.DPS)
	}
	if first.Rot != "22.05 с" {
		t.Errorf("ротация = %q", first.Rot)
	}
	if len(first.Chars) != 4 || first.Chars[0] != "Сандроне" {
		t.Errorf("персонажи = %v", first.Chars)
	}
	if first.Bar != 1 {
		t.Errorf("Bar первого = %v, want 1", first.Bar)
	}
	if b.Best != 249743 {
		t.Errorf("Best = %d", b.Best)
	}

	seen := map[string]bool{}
	for _, c := range b.Chars {
		if c.Count <= 0 {
			t.Errorf("у персонажа %q счётчик %d", c.Name, c.Count)
		}
		seen[c.Name] = true
	}
	for _, want := range []string{"Сандроне", "Одетта", "Яэ Мико", "Даника", "Алеша"} {
		if !seen[want] {
			t.Errorf("в списке персонажей нет %q", want)
		}
	}
	for i := 1; i < len(b.Chars); i++ {
		if b.Chars[i-1].Count < b.Chars[i].Count {
			t.Fatalf("персонажи не отсортированы по частоте: %v", b.Chars)
		}
	}
}

func TestParseBaselineNoTable(t *testing.T) {
	if _, err := ParseBaseline([]byte("<html><body>нет таблицы</body></html>")); err == nil {
		t.Fatal("ожидалась ошибка: таблицы нет")
	}
	if _, err := ParseBaseline([]byte("<table class='summary'><tr><td>без групп</td></tr></table>")); err == nil {
		t.Fatal("ожидалась ошибка: отрядов нет")
	}
}

func TestPluralAndFormat(t *testing.T) {
	cases := []struct {
		n    int
		want string
	}{
		{1, "отряд"}, {2, "отряда"}, {4, "отряда"}, {5, "отрядов"},
		{11, "отрядов"}, {21, "отряд"}, {22, "отряда"}, {25, "отрядов"},
	}
	for _, c := range cases {
		if got := plural(c.n, "отряд", "отряда", "отрядов"); got != c.want {
			t.Errorf("plural(%d) = %q, want %q", c.n, got, c.want)
		}
	}
	if got := formatNum(249743); got != "249\u00a0743" {
		t.Errorf("formatNum = %q", got)
	}
	if got := formatSize(16*1024*1024 + 600*1024); got != "16,6 МБ" {
		t.Errorf("formatSize = %q", got)
	}
}
