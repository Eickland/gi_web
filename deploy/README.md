# VPS: glupov.tech

Схема: **nginx на хосте** → `127.0.0.1:8091` → контейнер `giweb` → контейнер
`constructor` (Python, только внутри docker-сети). Порты 8080 и 8090 не
затрагиваются.

## 1. Что загрузить

На VPS должны лежать две папки рядом:

```
/opt/gi/gi_web
/opt/gi/gi_damage_project
```

`gi_damage_project/results/star_teams/star_teams_combat_cards.json` — уже
собранные карточки (сейчас 391 отряд). Если его пересобирали локально,
загрузите новый файл.

## 2. Запуск

```bash
cd /opt/gi/gi_web
docker compose -f compose.vps.yaml build
docker compose -f compose.vps.yaml up -d
```

Проверка:

```bash
curl -s http://127.0.0.1:8091/healthz
docker compose -f compose.vps.yaml ps
```

`giweb` публикуется только на `127.0.0.1:8091`. Наружу смотрит nginx.

## 3. Nginx и сертификат

DNS: `A glupov.tech → 80.66.65.119`.

Первый выпуск сертификата:

```bash
sudo mkdir -p /var/www/certbot
sudo cp deploy/nginx/glupov.tech.http.conf /etc/nginx/conf.d/glupov.tech.conf
sudo nginx -t && sudo systemctl reload nginx
sudo certbot certonly --webroot -w /var/www/certbot -d glupov.tech
```

После выпуска замените конфиг на боевой:

```bash
sudo cp deploy/nginx/glupov.tech.conf /etc/nginx/conf.d/glupov.tech.conf
sudo nginx -t && sudo systemctl reload nginx
```

Проверка: `https://glupov.tech/healthz`.

## 4. Мониторинг

В `compose.vps.yaml` поднимаются:

- `prometheus` — метрики сайта, конструктора и node-exporter (30 дней);
- `loki` + `promtail` — логи контейнеров и nginx (14 дней);
- `grafana` — дашборд `GIWeb — посещения и вычисления`;
- `node-exporter` — CPU, память, диск хоста.

Grafana доступна по адресу `https://glupov.tech/grafana/`. Перед первым
запуском задайте пароль администратора:

```bash
cd /opt/gi/gi_web
cp .env.example .env
# отредактируйте .env — задайте GRAFANA_ADMIN_PASSWORD
docker compose -f compose.vps.yaml up -d
```

Если `.env` не задан, используется временный пароль `change-me-now` —
обязательно смените его.

Метрики сайта: `giweb_http_requests_total`, `giweb_page_views_total`,
`giweb_unique_ips{date=...}`, `giweb_unique_ips_today`,
`giweb_unique_ips_total`, `giweb_request_duration_seconds`.
IP-адреса не хранятся в открытом виде: для подсчёта уникальных используется
SHA-256-хеш. Метрики конструктора: `constructor_requests_total{result=...}`,
`constructor_compute_duration_seconds`, `constructor_cache_hits_total`,
`constructor_teams`.

Счётчики посещений и хеши уникальных IP сохраняются в named volume
`giweb-state` (файл `/var/lib/giweb/metrics.json`, переменная
`GIWEB_METRICS_FILE`) и переживают пересборку/пересоздание контейнера
`giweb`. Исходные IP-адреса в файл не записываются. Счётчики HTTP-запросов
и задержек остаются в памяти и после рестарта начинаются заново.

Promtail читает Docker-логи через `/var/run/docker.sock` и access-логи
nginx из `/var/log/nginx`. Если не нужны логи, уберите `promtail` и `loki`
из compose и панель логов из дашборда.

## 5. Ограничения от наплыва

| Уровень | Ограничение |
|---|---|
| nginx | 2 запроса/с с IP на `/g/stellar/constructor`, burst 4, лишние — `429` |
| nginx | не больше 20 соединений с IP, `client_max_body_size 2m` |
| nginx | `proxy_read_timeout 20s`, `proxy_connect_timeout 3s` |
| Go `giweb` | контекст запроса конструктора 15 с, HTTP-клиент 15 с |
| Python-воркер | **1** одновременный тяжёлый расчёт, лишние сразу `429` |
| Python-воркер | жёсткий таймаут расчёта **8 с**, затем процесс убивается и поднимается заново |
| Python-воркер | `RLIMIT_CPU=10s`, `RLIMIT_AS=768 MiB` на дочерний процесс |
| Docker worker | `mem_limit: 1g`, `cpus: 1.0`, `pids_limit: 128`, read-only root |
| Docker giweb | `mem_limit: 512m`, `cpus: 1.0`, `pids_limit: 128`, read-only root |
| Логи | json-file, 10 МБ × 3 на сервис |

Если VPS слабее/сильнее — правьте `mem_limit`, `cpus` и аргументы
`--max-concurrent`, `--compute-timeout` в `compose.vps.yaml`.

## 6. Обновления

Карточки:

```bash
# локально
python -m scripts.render_combat_cards
# на VPS: заменить results/star_teams/star_teams_combat_cards.json
# и перечитать список отрядов
cd /opt/gi/gi_web
docker compose -f compose.vps.yaml restart constructor
```

Код воркера:

```bash
docker compose -f compose.vps.yaml build constructor
docker compose -f compose.vps.yaml up -d constructor
```

Код сайта:

```bash
docker compose -f compose.vps.yaml build giweb
docker compose -f compose.vps.yaml up -d giweb
```

Логи:

```bash
docker compose -f compose.vps.yaml logs -f constructor
```
