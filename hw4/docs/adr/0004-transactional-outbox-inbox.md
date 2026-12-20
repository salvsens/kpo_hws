# 0004. Transactional Outbox, Transactional Inbox и идемпотентность

Дата — 2026-12-19

## Статус

Принято

## Контекст

При асинхронной оплате возможны сбои в любой точке: падение сервиса после
записи в БД до публикации в брокер, падение после публикации до обновления
флага отправки, повторная доставка сообщения брокером или падение воркера
во время списания. Необходимо гарантировать доставку (`at-least-once`) и
однократное списание средств за заказ (`effectively exactly-once`). См.
[спецификацию](../spec.md), FR-4–FR-5.

## Решение

### 1. Orders Service — Transactional Outbox
- **Часть 1 (запись):** `POST /orders` в одной транзакции `orders-db`
  вставляет строку в `orders` (`status = 'NEW'`) и задачу в
  `outbox_messages` (`sent_at = NULL`). Невозможна ситуация «заказ создан,
  а событие на оплату потеряно».
- **Часть 2 (публикация):** фоновый Outbox Publisher периодически выбирает
  батч записей (`WHERE sent_at IS NULL ORDER BY created_at LIMIT N FOR UPDATE SKIP LOCKED`),
  публикует их в `orders.payment.requested` и проставляет `sent_at = NOW()`.
  Если процесс упадёт после публикации, но до коммита `sent_at`, запись
  будет опубликована повторно — дубликат безопасно обработает Payments.

### 2. Payments Service — Transactional Inbox + Transactional Outbox
- **Inbox часть 1 (приём):** Inbox Consumer читает `orders.payment.requested`
  и выполняет:
  `INSERT INTO inbox_messages (message_id, order_id, user_id, amount, status) VALUES (...) ON CONFLICT (order_id) DO NOTHING`.
  Уникальность именно по бизнес-ключу `order_id` отсекает любые дубликаты
  (как редоставки брокера, так и повторные публикации из Orders). После
  коммита отправляется `Ack` в JetStream.
- **Inbox часть 2 + Outbox часть 1 (обработка):** фоновый Inbox Processor
  выбирает записи `WHERE status = 'PENDING' ORDER BY received_at LIMIT N FOR UPDATE SKIP LOCKED`.
  Для каждой записи в **одной транзакции** `payments-db`:
  1. Выполняет попытку списания через CAS ([ADR-0002](0002-storage-and-cas.md)):
     - счёта нет → `FAILED` (`account_not_found`);
     - `balance < amount` → `FAILED` (`insufficient_funds`);
     - списание успешно → `SUCCEEDED`.
  2. Обновляет `inbox_messages SET status = 'PROCESSED', processed_at = NOW()`.
  3. Вставляет событие результата в `outbox_messages` (`UNIQUE(order_id)`).
  Поскольку списание, отметка `PROCESSED` и запись в Outbox фиксируются
  одной транзакцией, деньги списываются **ровно один раз** для успешного
  заказа и **ноль раз** для отклонённого.
- **Outbox часть 2 (отправка результата):** фоновый Outbox Publisher читает
  неотправленные записи `payments.outbox_messages`, публикует в
  `payments.order.result` и проставляет `sent_at = NOW()`.

### 3. Orders Service — идемпотентное обновление статуса
- Consumer читает `payments.order.result` и выполняет:
  `UPDATE orders SET status = $target, updated_at = NOW() WHERE id = $order_id AND status = 'NEW'`.
- Как отмечено в ТЗ, отдельный Transactional Inbox в Orders не требуется:
  переход из `NEW` в терминальный статус (`FINISHED`/`CANCELLED`)
  идемпотентен. После коммита отправляется `Ack`.

## Альтернативы

- **Прямая публикация в брокер из HTTP-хендлера без Outbox.** При отказе
  брокера или сбое между БД и брокером заказ зависнет в `NEW` навсегда.
- **Обработка оплаты прямо в JetStream-хендлере без таблицы Inbox.**
  Усложняет контроль повторных доставок, дедупликацию по `order_id` и
  связку с локальной транзакцией списания + Outbox.
- **Дедупликация только средствами брокера (`Nats-Msg-Id`).** Окно
  дедупликации брокера ограничено по времени и не защищает от повторной
  генерации события с новым ID.

## Последствия

- Все критические переходы защищены локальными ACID-транзакциями; распределённые
  транзакции (2PC) не требуются.
- Присутствует небольшая задержка (eventual consistency, десятки миллисекунд
  при интервале поллинга 50–100 мс) между созданием заказа и переходом в
  `FINISHED`/`CANCELLED`.
- Фоновые поллеры используют частичные индексы (`WHERE sent_at IS NULL`,
  `WHERE status = 'PENDING'`) и `SKIP LOCKED`, поэтому не создают лишней
  нагрузки на БД и безопасны при масштабировании воркеров.
