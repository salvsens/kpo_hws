import argparse
from concurrent.futures import ThreadPoolExecutor
import http.client
import json
import os
import subprocess
import time
import uuid


HOST = "127.0.0.1"


def request(port, method, path, expected_status, user_id=None, payload=None):
    headers = {}
    body = None
    if user_id is not None:
        headers["X-User-Id"] = user_id
    if payload is not None:
        headers["Content-Type"] = "application/json"
        body = json.dumps(payload).encode("utf-8")

    conn = http.client.HTTPConnection(HOST, port, timeout=15)
    try:
        conn.request(method, path, body=body, headers=headers)
        resp = conn.getresponse()
        raw = resp.read().decode("utf-8")
    finally:
        conn.close()

    if resp.status != expected_status:
        raise RuntimeError(
            f"{method} {path}: ожидался HTTP {expected_status}, получен {resp.status}. Ответ: {raw.strip()}"
        )
    if not raw:
        return None
    return json.loads(raw)


def wait_order_status(port, user_id, order_id, expected_statuses, timeout_sec=10.0):
    deadline = time.monotonic() + timeout_sec
    last = None
    while time.monotonic() < deadline:
        last = request(port, "GET", f"/orders/{order_id}", 200, user_id=user_id)
        if last["status"] in expected_statuses:
            return last
        time.sleep(0.1)
    raise RuntimeError(
        f"Заказ {order_id} не перешёл в {expected_statuses} за {timeout_sec}с. Последнее состояние: {last}"
    )


def run_basic(port, suffix):
    print("\n1. Базовые сценарии: успех, нехватка средств, нет счёта", flush=True)
    user_ok = f"demo-ok-{suffix}"
    user_no_acc = f"demo-noacc-{suffix}"

    request(port, "POST", "/accounts", 201, user_id=user_ok)
    request(port, "POST", "/accounts", 409, user_id=user_ok)
    acc = request(port, "POST", "/accounts/top-up", 200, user_id=user_ok, payload={"amount": 1000})
    assert acc["balance"] == 1000, f"Неожиданный баланс: {acc}"

    order_ok = request(
        port,
        "POST",
        "/orders",
        201,
        user_id=user_ok,
        payload={"amount": 350, "description": "Кружка «Я сдал КПО»"},
    )
    assert order_ok["status"] == "NEW"
    done_ok = wait_order_status(port, user_ok, order_ok["id"], {"FINISHED"})
    bal = request(port, "GET", "/accounts/balance", 200, user_id=user_ok)
    assert bal["balance"] == 650, f"Ожидался баланс 650, получен {bal}"
    print(f"  OK: заказ {done_ok['id']} -> FINISHED, баланс = {bal['balance']}", flush=True)

    order_poor = request(
        port,
        "POST",
        "/orders",
        201,
        user_id=user_ok,
        payload={"amount": 800, "description": "Слишком дорогой мерч"},
    )
    done_poor = wait_order_status(port, user_ok, order_poor["id"], {"CANCELLED"})
    bal = request(port, "GET", "/accounts/balance", 200, user_id=user_ok)
    assert bal["balance"] == 650, f"Баланс изменился при отказе: {bal}"
    print(f"  OK: заказ {done_poor['id']} (нехватка средств) -> CANCELLED, баланс = {bal['balance']}", flush=True)

    orders_list = request(port, "GET", "/orders", 200, user_id=user_ok)
    assert len(orders_list["orders"]) == 2, f"Ожидалось 2 заказа, получено {orders_list}"

    order_no_acc = request(
        port,
        "POST",
        "/orders",
        201,
        user_id=user_no_acc,
        payload={"amount": 100, "description": "Заказ без счёта"},
    )
    done_no_acc = wait_order_status(port, user_no_acc, order_no_acc["id"], {"CANCELLED"})
    print(f"  OK: заказ {done_no_acc['id']} (нет счёта) -> CANCELLED", flush=True)

    return user_ok, order_ok["id"]


def run_dedup(port, project, user_id, paid_order_id):
    print("\n2. Проверка effectively exactly-once при дубликате события оплаты", flush=True)
    env = dict(os.environ, GATEWAY_PORT=str(port))
    dup_msg_id = str(uuid.uuid4())
    dup_payload = json.dumps(
        {
            "message_id": dup_msg_id,
            "order_id": paid_order_id,
            "user_id": user_id,
            "amount": 350,
            "created_at": "2026-12-20T12:00:00Z",
        }
    )
    sql = (
        "INSERT INTO outbox_messages (id, aggregate_id, event_type, payload) "
        f"VALUES ('{dup_msg_id}', '{paid_order_id}', 'order.payment_requested', '{dup_payload}'::jsonb);"
    )
    subprocess.run(
        ["docker", "compose", "-p", project, "exec", "-T", "orders-db", "psql", "-U", "postgres", "-d", "orders", "-c", sql],
        env=env,
        check=True,
        stdout=subprocess.DEVNULL,
    )

    deadline = time.monotonic() + 5.0
    while time.monotonic() < deadline:
        out = subprocess.check_output(
            [
                "docker",
                "compose",
                "-p",
                project,
                "exec",
                "-T",
                "orders-db",
                "psql",
                "-U",
                "postgres",
                "-d",
                "orders",
                "-tAc",
                f"SELECT sent_at IS NOT NULL FROM outbox_messages WHERE id = '{dup_msg_id}';",
            ],
            env=env,
            text=True,
        ).strip()
        if out == "t":
            break
        time.sleep(0.1)

    time.sleep(0.4)
    bal = request(port, "GET", "/accounts/balance", 200, user_id=user_id)
    assert bal["balance"] == 650, f"Двойное списание! Ожидался баланс 650, получен {bal['balance']}"
    print(f"  OK: дубликат {dup_msg_id} для заказа {paid_order_id} доставлен и поглощён Inbox, баланс остался {bal['balance']}", flush=True)


def run_concurrent(port, suffix):
    print("\n3. Проверка конкурентных пополнений и списаний (CAS)", flush=True)
    user_race = f"demo-race-{suffix}"
    initial = 500
    top_ups = 10
    top_up_amount = 100
    order_count = 10
    order_amount = 150

    request(port, "POST", "/accounts", 201, user_id=user_race)
    request(port, "POST", "/accounts/top-up", 200, user_id=user_race, payload={"amount": initial})

    def do_top_up():
        request(port, "POST", "/accounts/top-up", 200, user_id=user_race, payload={"amount": top_up_amount})
        return None

    def do_order(idx):
        order = request(
            port,
            "POST",
            "/orders",
            201,
            user_id=user_race,
            payload={"amount": order_amount, "description": f"Параллельный заказ #{idx}"},
        )
        return order["id"]

    order_ids = []
    with ThreadPoolExecutor(max_workers=20) as pool:
        futures = [pool.submit(do_top_up) for _ in range(top_ups)]
        futures.extend(pool.submit(do_order, i) for i in range(order_count))
        for fut in futures:
            res = fut.result()
            if res is not None:
                order_ids.append(res)

    finished = 0
    for oid in order_ids:
        final = wait_order_status(port, user_race, oid, {"FINISHED", "CANCELLED"}, timeout_sec=15.0)
        if final["status"] == "FINISHED":
            finished += 1

    bal = request(port, "GET", "/accounts/balance", 200, user_id=user_race)["balance"]
    expected = initial + top_ups * top_up_amount - finished * order_amount
    assert bal >= 0 and bal == expected, f"Нарушена целостность баланса: got={bal}, want={expected} (finished={finished})"
    print(
        f"  OK: 10 пополнений и 10 заказов параллельно -> FINISHED={finished}, CANCELLED={order_count - finished}, баланс={bal}",
        flush=True,
    )


def run_recovery(port, project, user_id):
    print("\n4. Отказ и восстановление Payments Service (отложенная оплата через Outbox/JetStream)", flush=True)
    env = dict(os.environ, GATEWAY_PORT=str(port))
    compose = ["docker", "compose", "-p", project]

    try:
        subprocess.run([*compose, "stop", "payments"], env=env, check=True)
        err_resp = request(port, "GET", "/accounts/balance", 503, user_id=user_id)
        assert err_resp.get("service") == "payments", f"Ожидался service=payments, получено: {err_resp}"

        order = request(
            port,
            "POST",
            "/orders",
            201,
            user_id=user_id,
            payload={"amount": 150, "description": "Заказ во время падения Payments"},
        )
        assert order["status"] == "NEW"
        print(f"  Payments остановлен: баланс -> 503, заказ {order['id']} создан со статусом NEW", flush=True)
    finally:
        subprocess.run([*compose, "start", "payments"], env=env, check=True)
        deadline = time.monotonic() + 30.0
        while time.monotonic() < deadline:
            try:
                request(port, "GET", "/accounts/balance", 200, user_id=user_id)
                break
            except RuntimeError:
                time.sleep(0.3)

    done = wait_order_status(port, user_id, order["id"], {"FINISHED"}, timeout_sec=15.0)
    bal = request(port, "GET", "/accounts/balance", 200, user_id=user_id)
    assert bal["balance"] == 500, f"Ожидался баланс 500, получен {bal}"
    print(f"  OK: после запуска Payments заказ {done['id']} -> FINISHED, баланс = {bal['balance']}", flush=True)


def main():
    parser = argparse.ArgumentParser(description="Демонстрация сценариев «ВышМаркет».")
    parser.add_argument("--project", default="vyshmarket-demo")
    parser.add_argument("--port", type=int, default=8083)
    parser.add_argument("scenario", choices=("all", "basic", "concurrent", "recovery"))
    args = parser.parse_args()

    suffix = uuid.uuid4().hex[:8]
    request(args.port, "GET", "/healthz", 204)
    print(f"Gateway готов: http://{HOST}:{args.port}/swagger", flush=True)

    if args.scenario == "basic":
        run_basic(args.port, suffix)
        return
    if args.scenario == "concurrent":
        run_concurrent(args.port, suffix)
        return

    user_ok, order_ok_id = run_basic(args.port, suffix)
    if args.scenario == "all":
        run_dedup(args.port, args.project, user_ok, order_ok_id)
        run_concurrent(args.port, suffix)
        run_recovery(args.port, args.project, user_ok)
    elif args.scenario == "recovery":
        run_recovery(args.port, args.project, user_ok)

    print("\nВсе проверки демонстрации пройдены.", flush=True)


if __name__ == "__main__":
    main()
