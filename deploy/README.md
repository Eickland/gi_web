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

`gi_damage_project/combat_cards.json` — уже собранные карточки (сейчас 391
отряд). Если его пересобирали локально, загрузите новый файл.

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

## 4. Ограничения от наплыва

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

## 5. Обновления

Карточки:

```bash
# локально
python -m scripts.render_combat_cards
# на VPS: заменить combat_cards.json и перечитать список отрядов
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
