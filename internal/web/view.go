package web

import (
	"math"
	"strconv"
	"strings"
	"time"
)

// plural выбирает русскую форму слова: 1 отряд, 2 отряда, 5 отрядов.
func plural(n int, one, few, many string) string {
	if n < 0 {
		n = -n
	}
	if n%10 == 1 && n%100 != 11 {
		return one
	}
	if n%10 >= 2 && n%10 <= 4 && !(n%100 >= 12 && n%100 <= 14) {
		return few
	}
	return many
}

// formatNum вставляет неразрывные пробелы между разрядами: 249 743.
func formatNum(n int) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := strconv.Itoa(n)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteRune('\u00a0')
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// formatNumFloat округляет до целого и вставляет разряды: 2 901 875.
func formatNumFloat(n float64) string {
	return formatNum(int(math.Round(n)))
}

// formatPct — доля в проценты без дробной части: 0,47 -> «47%».
func formatPct(x float64) string {
	return strconv.Itoa(int(math.Round(x*100))) + "%"
}

// formatFloat1 — одно число после запятой: 21,5.
func formatFloat1(x float64) string {
	return strings.Replace(strconv.FormatFloat(x, 'f', 1, 64), ".", ",", 1)
}

// formatSize — размер файла по-русски: 16,6 МБ.
func formatSize(n int64) string {
	const mb = 1024 * 1024
	if n >= mb {
		return strings.Replace(strconv.FormatFloat(float64(n)/mb, 'f', 1, 64), ".", ",", 1) + " МБ"
	}
	if n >= 1024 {
		return strconv.FormatInt(n/1024, 10) + " КБ"
	}
	return strconv.FormatInt(n, 10) + " Б"
}

// formatTime — дата обновления страницы.
func formatTime(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.Format("02.01.2006, 15:04")
}
