# ВышМаркет

ДЗ №4 по конструированию программного обеспечения (асинхронное межсервисное взаимодействие).
Интернет-магазин состоит из трёх микросервисов на Go: **API Gateway**, **Payments Service** и **Orders Service**.
Пользователь создаёт счёт, пополняет его и оформляет заказы; оплата заказа выполняется асинхронно через **NATS JetStream** с гарантией доставки `at-least-once`, семантикой `effectively exactly-once` при списании средств и защитой баланса от гонок через **CAS**.

- [Спецификация](docs/spec.md)
- [OpenAPI 3.0](docs/openapi.yaml)
- [Postman-коллекция](docs/postman_collection.json)
- [Архитектурные решения (ADR)](docs/adr/)
- [Журнал использования ИИ](AI_USAGE.md)

## Запуск

Требуется Docker Compose (с флагом `--wait`). Из корня репозитория перейдите в `hw4`:

```sh
cd hw4
docker compose up --build --wait
docker compose ps
curl -i http://127.0.0.1:8080/healthz
```

Все 6 контейнеров (`gateway`, `payments`, `orders`, `payments-db`, `orders-db`, `nats`) перейдут в состояние `healthy`. Миграции PostgreSQL и стримы NATS JetStream применяются автоматически при старте сервисов.

- **Swagger UI:** http://127.0.0.1:8080/swagger
- **OpenAPI YAML:** http://127.0.0.1:8080/openapi.yaml
- **Postman:** импортируйте [docs/postman_collection.json](docs/postman_collection.json)

Порт Gateway на хосте задаётся переменной `GATEWAY_PORT` (по умолчанию `8080`). Команда `docker compose down` останавливает систему с сохранением томов БД и JetStream (`docker compose down -v` удаляет данные).

## Демонстрация

Для автоматического сквозного прогона всех сценариев (нужны Make и Python 3):

```sh
make demo
```

Команда поднимает отдельный проект `vyshmarket-demo` на порту `DEMO_PORT` (`8083`) и проверяет:

1. **Базовые сценарии:** создание счёта (`201` и повтор `409`), пополнение (`1000`), успешный заказ (`350` → `FINISHED`, баланс `650`), заказ при нехватке средств (`800` → `CANCELLED`, баланс `650`), заказ пользователя без счёта (`CANCELLED`), список заказов.
2. **`effectively exactly-once` на дубликате:** инъекция повторного события оплаты с новым `message_id` для уже оплаченного `order_id` в `orders-db.outbox_messages`; событие уходит в NATS, поглощается Transactional Inbox в Payments, баланс остаётся `650`.
3. **Параллельные операции по балансу (CAS):** 10 пополнений и 10 заказов одновременно на один счёт; проверка инварианта `balance >= 0` и точного равенства `balance == initial + sum(topups) - sum(finished)`.
4. **Отказ и восстановление Payments Service:** остановка контейнера `payments` (запросы баланса отдают `503` с `service: payments`), создание нового заказа (`201`, статус `NEW`), запуск `payments` и автоматический переход заказа в `FINISHED`.

Остановка демонстрационного стенда: `make demo-down`.

## Архитектура

Один Go-модуль собирается в три исполняемых файла и упаковывается в три минимальных Alpine-контейнера. Каждый бизнес-сервис владеет собственной базой PostgreSQL (паттерн **Database per Service**). Наружу открыт только порт `gateway`; остальные сервисы, БД и брокер изолированы в сети `backend`.

| Компонент | Ответственность | Хранилище |
| --- | --- | --- |
| [API Gateway](internal/gateway/) | Только роутинг HTTP-запросов (`/accounts*` → Payments, `/orders*` → Orders), тайм-ауты, раздача `/openapi.yaml` и `/swagger`. | Без состояния |
| [Payments Service](internal/payments/) | Создание счёта (`<= 1` на `user_id`), пополнение с CAS, просмотр баланса, асинхронное списание через Transactional Inbox + Outbox. | `payments-db` (PostgreSQL 17) |
| [Orders Service](internal/orders/) | Создание заказа с Transactional Outbox, список заказов, статус заказа, идемпотентный приём результатов оплаты. | `orders-db` (PostgreSQL 17) |
| [NATS JetStream](internal/mq/) | Персистентный брокер сообщений с `at-least-once` доставкой (стримы `ORDERS` и `PAYMENTS`). | Том `nats-data` |

### Публичный HTTP API (через Gateway)

Во всех пользовательских запросах передаётся заголовок `X-User-Id` (1–64 ASCII-символа `[A-Za-z0-9._-]`). Денежные суммы и баланс хранятся в целых минимальных единицах (`int64`).

| Запрос | Сервис | Назначение |
| --- | --- | --- |
| `POST /accounts` | Payments | Создать счёт для `X-User-Id` (`201`, повтор — `409`). |
| `POST /accounts/top-up` | Payments | Пополнить счёт на `amount > 0` (`200`, нет счёта — `404`). |
| `GET /accounts/balance` | Payments | Посмотреть текущий баланс счёта (`200`, нет счёта — `404`). |
| `POST /orders` | Orders | Создать заказ `{amount, description}` со статусом `NEW` и запустить оплату (`201`). |
| `GET /orders` | Orders | Список заказов пользователя от новых к старым (`200`). |
| `GET /orders/{order_id}` | Orders | Статус отдельного заказа (`200`, чужой/отсутствующий — `404`). |
| `GET /healthz` | Все 3 | Проверка готовности (`204`). |

## Сценарий асинхронного взаимодействия

```mermaid
sequenceDiagram
    actor User as Пользователь
    participant GW as API Gateway
    participant Orders as Orders Service
    participant ODB as orders-db
    participant NATS as NATS JetStream
    participant Payments as Payments Service
    participant PDB as payments-db

    User ->> GW: POST /orders (X-User-Id, amount, description)
    GW ->> Orders: Проксирование запроса
    Orders ->> ODB: TX: INSERT orders (NEW) + INSERT outbox_messages
    ODB -->> Orders: COMMIT
    Orders -->> GW: 201 Created (status: NEW)
    GW -->> User: 201 Created (status: NEW)

    loop Outbox Publisher (Orders)
        Orders ->> ODB: SELECT unsent FOR UPDATE SKIP LOCKED
        Orders ->> NATS: Publish orders.payment.requested (Nats-Msg-Id)
        Orders ->> ODB: UPDATE outbox_messages SET sent_at = NOW()
    end

    NATS ->> Payments: Доставка orders.payment.requested (at-least-once)
    Payments ->> PDB: INSERT inbox_messages ON CONFLICT (order_id) DO NOTHING
    Payments -->> NATS: Ack (только после COMMIT в БД)

    loop Inbox Processor (Payments)
        Payments ->> PDB: TX: SELECT PENDING FOR UPDATE SKIP LOCKED
        Payments ->> PDB: CAS UPDATE accounts (WHERE version = v AND balance >= amount)
        Payments ->> PDB: UPDATE inbox_messages SET status = PROCESSED
        Payments ->> PDB: INSERT outbox_messages (SUCCEEDED / FAILED)
        PDB -->> Payments: COMMIT
    end

    loop Outbox Publisher (Payments)
        Payments ->> PDB: SELECT unsent FOR UPDATE SKIP LOCKED
        Payments ->> NATS: Publish payments.order.result (Nats-Msg-Id)
        Payments ->> PDB: UPDATE outbox_messages SET sent_at = NOW()
    end

    NATS ->> Orders: Доставка payments.order.result
    Orders ->> ODB: UPDATE orders SET status = FINISHED/CANCELLED WHERE id = $1 AND status = 'NEW'
    Orders -->> NATS: Ack (только после COMMIT в БД)
```

### Конечный автомат заказа

```mermaid
stateDiagram-v2
    [*] --> NEW: POST /orders
    NEW --> FINISHED: payment.succeeded
    NEW --> CANCELLED: payment.failed (account_not_found / insufficient_funds)
    FINISHED --> [*]
    CANCELLED --> [*]
```

## Паттерны отказоустойчивости при асинхронном взаимодействии

### 1. At-least-once доставка (NATS JetStream)
- Стримы `ORDERS` (`orders.payment.requested`) и `PAYMENTS` (`payments.order.result`) используют файловое хранилище (`FileStorage`), поэтому сообщения сохраняются на диске и переживают перезапуск брокера или сервисов.
- Консьюмеры работают в режиме `AckExplicitPolicy` с durable-именами (`payments-inbox`, `orders-payment-results`).
- Вызов `Ack()` происходит **строго после** успешного коммита транзакции в PostgreSQL. При сбое БД вызывается `Nak()` (либо истекает `AckWait`), и брокер доставляет сообщение повторно.

### 2. Transactional Outbox (Orders Service и Payments Service)
- Бизнес-изменение и исходящее событие сохраняются **в одной локальной ACID-транзакции**:
  - в `orders-db`: вставка `orders` и `outbox_messages`;
  - в `payments-db`: списание с `accounts`, перевод `inbox_messages` в `PROCESSED` и вставка `outbox_messages`.
- Исключается проблема dual-write («заказ сохранился, а публикация в брокер упала и событие потерялось»).
- Фоновый Outbox Publisher выбирает неотправленные строки через частичный индекс (`WHERE sent_at IS NULL`) и `FOR UPDATE SKIP LOCKED`, что безопасно при запуске нескольких реплик воркера.
- При падении сервиса после публикации в NATS, но до `UPDATE sent_at`, запись будет опубликована ещё раз — это штатный случай `at-least-once`, который нейтрализует получатель.

### 3. Transactional Inbox и `effectively exactly-once` (Payments Service)
- Приём и обработка разделены на два этапа:
  1. **Inbox Consumer** сохраняет входящее событие в `inbox_messages` командой `INSERT ... ON CONFLICT (order_id) DO NOTHING`. Уникальность именно по бизнес-ключу `order_id` гарантирует дедупликацию, даже если отправитель сгенерировал новое сообщение с другим `message_id` или окно `Nats-Msg-Id` брокера истекло.
  2. **Inbox Processor** в **одной ACID-транзакции** `payments-db` захватывает `PENDING`-запись (`FOR UPDATE SKIP LOCKED`), пытается списать сумму со счёта, переводит Inbox-запись в `PROCESSED` и записывает событие результата в `outbox_messages` (`UNIQUE(order_id)`).
- Благодаря единой транзакции невозможны ни двойное списание, ни ситуация «деньги списаны, а событие в Orders не поставлено в Outbox». Это обеспечивает семантику **effectively exactly-once** при списании средств поверх `at-least-once` транспорта.

### 4. Идемпотентное обновление статуса заказа (Orders Service)
- В Orders Service отдельный Transactional Inbox не нужен (как отмечено в ТЗ): переход статуса выполняется условным запросом `UPDATE orders SET status = $1, updated_at = NOW() WHERE id = $2 AND status = 'NEW'`.
- Терминальные статусы `FINISHED` и `CANCELLED` не перезаписываются при повторных или запоздалых доставках событий.

### 5. Защита баланса при параллельных операциях — CAS (Optimistic Locking)
- Таблица `accounts` содержит колонку `version` и ограничение `CHECK (balance >= 0)`.
- Пополнение (`POST /accounts/top-up`) и списание (Inbox Processor) читают текущие `balance` и `version`, а затем выполняют атомарное условное обновление:
  - пополнение: `UPDATE accounts SET balance = balance + $1, version = version + 1 WHERE user_id = $2 AND version = $3`;
  - списание: `UPDATE accounts SET balance = balance - $1, version = version + 1 WHERE user_id = $2 AND version = $3 AND balance >= $1`.
- Если конкурирующая транзакция успела изменить счёт (`RowsAffected == 0`), выполняется перечитывание актуального состояния и повторная попытка (до 32 ретраев). Параллельные пополнения и списания не теряют обновления и не уводят баланс в минус.

### Поведение при сбоях

| Сценарий сбоя | Поведение системы |
| --- | --- |
| **Остановлен Payments Service** | Запросы `/accounts*` через Gateway возвращают `503` с `service: payments`. Создание заказа (`POST /orders`) продолжает работать (`201`, статус `NEW`), задача ждёт в NATS JetStream и оплачивается сразу после старта Payments. |
| **Остановлен Orders Service** | Операции со счётом работают штатно. Результаты уже оплаченных заказов ждут в стриме `PAYMENTS` и обновляют статусы после старта Orders. |
| **Временная недоступность NATS** | Заказы и результаты оплаты накапливаются в таблицах `outbox_messages` (`sent_at IS NULL`) и автоматически отправляются, как только брокер снова доступен. |
| **Дубликат события оплаты** | `Nats-Msg-Id` отсекает повторы в окне брокера; `inbox_messages` с `UNIQUE(order_id)` гарантированно поглощает любые дубликаты на уровне БД. Деньги списываются строго один раз. |
| **Падение Payments в момент списания** | Транзакция PostgreSQL откатывается целиком; запись `inbox_messages` остаётся `PENDING` и обрабатывается после перезапуска. |

## Разработка и проверки

Все команды запускаются из `hw4`:

```sh
make check      # форматирование (gofumpt/goimports), go vet, golangci-lint v2, go test
make test-race  # тесты с детектором гонок (-race)
make build      # сборка bin/gateway, bin/payments, bin/orders
make cover      # отчёт о покрытии тестами
make demo       # сквозная проверка всех сценариев в Docker Compose
```
