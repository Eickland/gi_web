# Каталог готовых страниц

Сюда кладутся HTML-страницы, на которые ссылается `content.json`:

- `звездные команды v3.html` — базовая линия;
- `ростеры звездных команд v3.html` — ростеры;
- `инвест звездных команд.html` — порядок инвестиций;
- `инвест-N.html` — лучшие отряды на N косте (подхватываются автоматически).

Файлы сгенерированы скриптами основного проекта `gi_damage`
(`scripts/render_new_teams_pdf.py`, `scripts/render_all_rosters.py`,
`scripts/render_all_invest.py`, `scripts/render_teams_at_cost.py`).

Для локального запуска каталог можно не заполнять, а указать путь к проекту:

```powershell
go run . -content "C:\Users\Kirill\gi_damage_project"
```
