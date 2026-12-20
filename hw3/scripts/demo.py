import argparse
import http.client
import io
import json
import os
import subprocess
import uuid
import zipfile


HOST = "127.0.0.1"
VALID_PROJECT = {
    "project/go.mod": "module example.com/demo\n\ngo 1.26\n",
    "project/main.go": "package main\n\nfunc main() {}\n",
}


def archive(files):
    data = io.BytesIO()
    with zipfile.ZipFile(data, "w") as zip_file:
        for path, content in files.items():
            zip_file.writestr(path, content)
    return data.getvalue()


def request(port, method, path, expected_status, body=None, headers=None):
    connection = http.client.HTTPConnection(HOST, port, timeout=20)
    try:
        connection.request(method, path, body=body, headers=headers or {})
        response = connection.getresponse()
        data = response.read().decode("utf-8")
    finally:
        connection.close()

    print(f"{method} {path} → HTTP {response.status}", flush=True)
    if response.status != expected_status:
        raise RuntimeError(f"Ожидался HTTP {expected_status}. Ответ Gateway: {data.strip()}")
    return json.loads(data)


def submit(port, assignment_id, artifact, expected_status):
    boundary = f"vysbuild-{uuid.uuid4().hex}"
    parts = []
    for name, value in (("student", "Анна Смирнова"), ("assignment_id", assignment_id)):
        parts.append(
            (
                f"--{boundary}\r\n"
                f'Content-Disposition: form-data; name="{name}"\r\n\r\n'
                f"{value}\r\n"
            ).encode("utf-8")
        )
    parts.append(
        (
            f"--{boundary}\r\n"
            'Content-Disposition: form-data; name="file"; filename="work.zip"\r\n'
            "Content-Type: application/zip\r\n\r\n"
        ).encode("utf-8")
    )
    parts.extend((artifact, f"\r\n--{boundary}--\r\n".encode("utf-8")))
    return request(
        port,
        "POST",
        "/submissions",
        expected_status,
        body=b"".join(parts),
        headers={"Content-Type": f"multipart/form-data; boundary={boundary}"},
    )


def show_report(port, result, expected_status):
    submission_id = result["submission"]["submission_id"]
    report_path = f"/submissions/{submission_id}/report"
    report = request(port, "GET", report_path, 200)
    if report != result["report"] or report["status"] != expected_status:
        raise RuntimeError(f"Ожидался сохранённый отчёт со статусом {expected_status}.")
    for check in report["checks"]:
        print(f"  {check['id']} — {check['message']}")
    print(f"Карточка {report['status']} — http://{HOST}:{port}{result['view_url']}")


def show_summary(port, assignment_id, *, passed, failed, missing):
    summary = request(port, "GET", f"/assignments/{assignment_id}/reports", 200)
    expected = {
        "total": passed + failed + missing,
        "passed": passed,
        "failed": failed,
        "report_missing": missing,
    }
    print(json.dumps(summary["counts"], ensure_ascii=False))
    if summary["counts"] != expected:
        raise RuntimeError(f"Ожидались счётчики {expected}.")
    for entry in summary["submissions"]:
        print(f"  {entry['submission']['submission_id']} — {entry['status']}")


def run_reports(port, assignment_id):
    print("\nЗелёный и красный отчёты", flush=True)
    show_report(port, submit(port, assignment_id, archive(VALID_PROJECT), 201), "passed")
    readme = archive({"README.md": "# Только README\n"})
    show_report(port, submit(port, assignment_id, readme, 201), "failed")
    show_summary(port, assignment_id, passed=1, failed=1, missing=0)


def run_recovery(port, assignment_id, project, *, passed, failed):
    env = dict(os.environ, GATEWAY_PORT=str(port))
    compose = ["docker", "compose", "-p", project]
    print("\nОтказ Analyze и повтор анализа", flush=True)
    try:
        subprocess.run([*compose, "stop", "analyze"], env=env, check=True)
        failure = submit(port, assignment_id, archive(VALID_PROJECT), 503)
        submission_id = failure.get("submission_id")
        if failure.get("code") != "service_unavailable" or failure.get("service") != "analyze" or not submission_id:
            raise RuntimeError(f"Ожидалась ошибка Analyze с ID сдачи. Ответ: {failure}")
        print(f"{failure['code']} ({failure['service']}) — {failure['message']}")
        print(f"Сдача сохранена — {submission_id}", flush=True)
    finally:
        subprocess.run([*compose, "start", "--wait", "--wait-timeout", "30", "analyze"], env=env, check=True)

    missing = request(port, "GET", f"/submissions/{submission_id}/report", 404)
    if missing.get("code") != "report_not_found":
        raise RuntimeError(f"Ожидалась ошибка report_not_found. Ответ: {missing}")
    show_summary(port, assignment_id, passed=passed, failed=failed, missing=1)
    retry_path = f"/submissions/{submission_id}/analyze"
    recovered = request(port, "POST", retry_path, 200)
    if request(port, "POST", retry_path, 200) != recovered:
        raise RuntimeError("Повторный запрос изменил сохранённый отчёт.")
    show_report(port, recovered, "passed")
    show_summary(port, assignment_id, passed=passed + 1, failed=failed, missing=0)


def main():
    parser = argparse.ArgumentParser(description="Показать сценарии ВышBuild через Gateway.")
    parser.add_argument("--project", required=True)
    parser.add_argument("--port", type=int, required=True)
    parser.add_argument("scenario", choices=("all", "reports", "recovery"))
    args = parser.parse_args()
    assignment_id = f"demo-{uuid.uuid4().hex[:8]}"
    print(f"Задание — {assignment_id}", flush=True)
    if args.scenario in ("all", "reports"):
        run_reports(args.port, assignment_id)
    if args.scenario in ("all", "recovery"):
        existing_report_count = 1 if args.scenario == "all" else 0
        run_recovery(args.port, assignment_id, args.project, passed=existing_report_count, failed=existing_report_count)

    print(f"\nСводка — http://{HOST}:{args.port}/assignments/{assignment_id}/reports")


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, RuntimeError, subprocess.CalledProcessError) as error:
        raise SystemExit(f"Демонстрация прервана. {error}") from None
