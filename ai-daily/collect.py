"""Fetch both official representations of a single AIHOT issue."""
from datetime import date, datetime, timedelta, timezone
from html import unescape
import json
import os
from pathlib import Path
import re
import uuid

import requests

CST = timezone(timedelta(hours=8))
SITE = "https://aihot.news"


def contains_copy(text, value):
    # The page also embeds content in nested JSON strings.
    for _ in range(2):
        if value in text:
            return True
        value = json.dumps(value, ensure_ascii=False)[1:-1]
    return value in text


def validate(day, page, raw):
    payload = json.loads(raw)
    report = payload["report"]
    if payload["schemaVersion"] != 1 or report["date"] != day:
        raise ValueError("wrong JSON version or day")
    canonical = f"{SITE}/daily/{day}"
    if report["links"]["aihot"] != canonical:
        raise ValueError("wrong canonical URL")
    document = page.decode()
    if "<html" not in document or "</html>" not in document or canonical not in document:
        raise ValueError("incomplete or stale page")
    visible = unescape(re.sub(r"<(script|style)\b.*?</\1>", "", document, flags=re.S | re.I))
    text = unescape(document)
    lead = report["lead"]
    if not lead.get("title") or not lead.get("leadParagraph", lead.get("summary")):
        raise ValueError("empty lead")
    items = [lead]
    for section in report["sections"]:
        # The page promotes the lead and hides its section if nothing else remains.
        has_other = any(item["title"] != lead["title"] for item in section["items"])
        if has_other and section["label"] not in visible:
            raise ValueError(f"missing section: {section['label']}")
        items.extend(section["items"])
    items.extend(item for item in report.get("flashes", []) if isinstance(item, dict))
    if len(items) < 2:
        raise ValueError("missing stories")
    for item in items:
        if not item.get("title") or item["title"] not in visible:
            raise ValueError(f"missing story title: {item.get('title')!r}")
        for field in ("title", "summary", "leadParagraph"):
            if item.get(field) and not contains_copy(text, item[field]):
                raise ValueError(f"HTML and JSON disagree on {field}")
    return len(items)


def fetch(day):
    actor = uuid.uuid5(uuid.NAMESPACE_URL, "https://github.com/teddyli18000/source-notes/ai-daily")
    with requests.Session() as client:
        client.headers["User-Agent"] = f"aihot-api/2.0.0 aihot-actor/{actor}"
        def read(path):
            result = client.get(SITE + path, timeout=30)
            result.raise_for_status()
            return result.content
        raw = read("/api/v1/dailies/" + day)
        page = read("/daily/" + day)
    print(day, validate(day, page, raw), "stories", len(page), len(raw), "bytes")
    return page, raw


def main():
    import time
    now = datetime.now(CST)
    requested = os.getenv("DAY")
    cron = os.getenv("CRON")
    print("Started", now.isoformat(), cron or "manual", flush=True)
    target = now.replace(hour=8, minute=1, second=0, microsecond=0)
    if cron:
        minute, hour = map(int, cron.split()[:2])
        scheduled = now.replace(hour=(hour + 8) % 24, minute=minute, second=0, microsecond=0)
        if scheduled > now:
            scheduled -= timedelta(days=1)
        target = target.replace(day=scheduled.day, month=scheduled.month, year=scheduled.year)
        print("Scheduled", scheduled.isoformat(), flush=True)
        time.sleep(max(0, (target - now).total_seconds()))
    day = date.fromisoformat(requested).isoformat() if requested else target.date().isoformat()
    folder = Path("ai-daily/data") / day.replace("-", "/")
    page_path, raw_path = [folder / ("aihot-daily." + ext) for ext in ("html", "json")]
    if page_path.exists() and raw_path.exists():
        try:
            validate(day, page_path.read_bytes(), raw_path.read_bytes())
        except (ValueError, KeyError, TypeError, AttributeError) as exc:
            print("Repairing invalid pair:", exc)
        else:
            print(day, "already complete")
            return
    # Both cron and workflow_dispatch can arrive before the origin is ready.
    deadline = target + timedelta(minutes=4)
    retries = 0
    while True:
        try:
            page, raw = fetch(day)
            break
        except (requests.RequestException, ValueError, KeyError) as exc:
            current = datetime.now(CST)
            if day == target.date().isoformat() and target <= current < deadline:
                delay = 60
            else:
                transient = isinstance(exc, (requests.Timeout, requests.ConnectionError)) or (
                    isinstance(exc, requests.HTTPError) and exc.response is not None
                    and (exc.response.status_code == 429 or exc.response.status_code >= 500)
                )
                if not transient or retries >= 2:
                    raise
                retries += 1
                delay = 30
            print(day, exc, f"retrying in {delay}s", flush=True)
            time.sleep(delay)
    folder.mkdir(parents=True, exist_ok=True)
    page_path.write_bytes(page)
    raw_path.write_bytes(raw)


if __name__ == "__main__":
    main()
