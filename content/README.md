# Каталог готовых страниц

Основные страницы теперь лежат в `../gi_damage_project/results/`:

- `results/star_teams/звездные команды.html` — базовая линия;
- `results/star_teams/ростеры звездных команд.html` — ростеры;
- `results/star_teams/инвест звездных команд.html` — порядок инвестиций;
- `results/star_teams/инвест-N.html` — лучшие отряды на N косте
  (подхватываются автоматически);
- `results/star_teams/star_teams_combat_cards.json` — боевые карточки;
- `results/liyue/` — страницы и карточки Ли Юэ.

Файлы сгенерированы скриптами основного проекта `gi_damage`
(`scripts/render_new_teams_pdf.py`, `scripts/render_all_rosters.py`,
`scripts/render_all_invest.py`, `scripts/render_teams_at_cost.py`,
`scripts/render_combat_cards.py`).

Для локального запуска этот каталог можно не заполнять, а указать путь к
проекту:

```powershell
go run . -content "C:\Users\Kirill\gi_damage_project"
```
