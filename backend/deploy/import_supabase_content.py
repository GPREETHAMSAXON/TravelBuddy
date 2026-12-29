#!/usr/bin/env python3
"""Copy the content admin panel's data from its Supabase project.

One-time move of what the panel managed in Supabase (Explore map tags,
destinations, hotels, reels, Home sections and items) into the TravelBuddy
backend's content schema, with every photo and video it uses.

Reads with the project's public anon key, so it gets what the app could see:
active rows only. Writes, into OUT_DIR:
  content.sql   rows to load (existing rows with the same id are kept)
  files/        the photos and videos, to upload to the content bucket

Usage (import-content.sh runs this for you):
  SUPABASE_URL=https://<ref>.supabase.co SUPABASE_ANON_KEY=... \\
  CONTENT_BASE=https://media.<host>/travelbuddy-content \\
  python3 import_supabase_content.py OUT_DIR

Standard library only.
"""
from __future__ import annotations

import json
import os
import re
import sys
import urllib.parse
import urllib.request

URL = os.environ.get("SUPABASE_URL", "").rstrip("/")
KEY = os.environ.get("SUPABASE_ANON_KEY", "")
BASE = os.environ.get("CONTENT_BASE", "").rstrip("/")

# Our columns per table (backend/api/migrations/00016_content.sql).
COLUMNS = {
    "place_tags": "id name sort_order is_active created_at updated_at",
    "destinations": "id name description state city country latitude longitude image_paths category subtitle "
    "rating_label duration_label distance_label adult_price child_price best_season estimated_budget "
    "is_featured is_active created_at updated_at",
    "hotels": "id name address city latitude longitude description phone website price_per_night rating_label "
    "amenities image_paths source_id is_active created_at updated_at",
    "reels": "id title location description image_path video_path tags facts highlights tips sort_order "
    "is_active starts_at ends_at created_at updated_at",
    "app_content_sections": "key screen title is_visible sort_order updated_at",
    "app_media_items": "id placement title subtitle badge_text caption slogan distance_label rating_label "
    "duration_label price_label adult_price child_price tags image_url storage_path icon color link "
    "sort_order is_active starts_at ends_at created_at updated_at",
}
# Bucket each file column was stored in upstream.
FILES = {
    "destinations": [("image_paths", "destination-images")],
    "hotels": [("image_paths", "destination-images")],
    "reels": [("image_path", "reel-media"), ("video_path", "reel-media")],
    "app_media_items": [("storage_path", "app-media")],
}
SAFE_NAME = re.compile(r"^[\w.-]+$")


def get(table: str) -> list[dict]:
    q = urllib.parse.urlencode({"select": "*"})
    req = urllib.request.Request(f"{URL}/rest/v1/{table}?{q}", headers={"apikey": KEY, "Authorization": f"Bearer {KEY}"})
    with urllib.request.urlopen(req, timeout=30) as res:
        return json.load(res)


def download(bucket: str, name: str, out: str) -> bool:
    if not SAFE_NAME.match(name):
        print(f"  skipped odd file name {name!r}")
        return False
    path = os.path.join(out, "files", name)
    if os.path.exists(path):
        return True
    try:
        with urllib.request.urlopen(f"{URL}/storage/v1/object/public/{bucket}/{urllib.parse.quote(name)}", timeout=120) as res:
            data = res.read()
    except Exception as e:  # noqa: BLE001 - report and go on
        print(f"  could not download {bucket}/{name}: {e}")
        return False
    with open(path, "wb") as f:
        f.write(data)
    return True


def sql_insert(table: str, rows: list[dict], conflict: str, update: list[str] | None = None) -> str:
    cols = COLUMNS[table].split()
    present = [c for c in cols if any(c in r for r in rows)]
    if not rows or not present:
        return f"-- {table}: nothing to copy\n"
    data = json.dumps([{c: r.get(c) for c in present if c in r} for r in rows], ensure_ascii=False)
    tag = "$tbjson$"
    assert tag not in data
    col_list = ", ".join(present)
    action = "DO NOTHING"
    if update:
        action = "DO UPDATE SET " + ", ".join(f"{c} = excluded.{c}" for c in update if c in present)
    return (
        f"INSERT INTO content.{table} ({col_list})\n"
        f"SELECT {col_list} FROM jsonb_populate_recordset(NULL::content.{table}, {tag}{data}{tag}::jsonb)\n"
        f"ON CONFLICT ({conflict}) {action};\n"
    )


def main() -> int:
    if not (URL and KEY and BASE) or len(sys.argv) != 2:
        print(__doc__, file=sys.stderr)
        return 2
    out = sys.argv[1]
    os.makedirs(os.path.join(out, "files"), exist_ok=True)

    data = {t: get(t) for t in COLUMNS}
    for t, rows in data.items():
        print(f"{t}: {len(rows)} rows")

    files = 0
    for table, specs in FILES.items():
        for row in data[table]:
            for col, bucket in specs:
                v = row.get(col)
                for name in v if isinstance(v, list) else ([v] if v else []):
                    files += download(bucket, name, out)
    print(f"files: {files}")

    # Home items point at their picture by full URL: make it ours.
    for item in data["app_media_items"]:
        p = item.get("storage_path")
        item["image_url"] = f"{BASE}/{p}" if p else ""

    # Tags every destination needs, even if a tag itself is switched off upstream.
    tags = {t["name"] for t in data["place_tags"]}
    for d in data["destinations"]:
        if d.get("category") and d["category"] not in tags:
            data["place_tags"].append({"name": d["category"], "sort_order": 100, "is_active": True})
            tags.add(d["category"])

    sql = ["BEGIN;"]
    # Tags by name (ours were seeded with the same names and other ids).
    sql.append(sql_insert("place_tags", [{k: v for k, v in t.items() if k != "id"} for t in data["place_tags"]],
                          "name", ["sort_order", "is_active"]))
    sql.append(sql_insert("destinations", data["destinations"], "id"))
    sql.append(sql_insert("hotels", data["hotels"], "id"))
    sql.append(sql_insert("reels", data["reels"], "id"))
    sql.append(sql_insert("app_content_sections", data["app_content_sections"], "key",
                          ["screen", "title", "is_visible", "sort_order"]))
    his_categories = [i["id"] for i in data["app_media_items"] if i.get("placement") == "category" and i.get("id")]
    if his_categories:
        # His Home categories replace the starter ones seeded here.
        ids = ", ".join("'" + i.replace("'", "") + "'" for i in his_categories)
        sql.append("DELETE FROM content.app_media_items WHERE placement = 'category' AND created_by IS NULL\n"
                   f"  AND id NOT IN ({ids});")
    sql.append(sql_insert("app_media_items", data["app_media_items"], "id"))
    sql.append("COMMIT;")
    with open(os.path.join(out, "content.sql"), "w", encoding="utf-8") as f:
        f.write("\n".join(sql) + "\n")
    print(f"wrote {os.path.join(out, 'content.sql')}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
