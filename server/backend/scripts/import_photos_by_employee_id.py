#!/usr/bin/env python3
"""
Bulk-import employee photos named by employee ID (<employee_id>.jpg) into the Attendance Server.

For each image (or <employee_id>/ subfolder of images):
1. Looks up existing user by employee_id via GET /api/users.
2. Creates the user via POST /api/users if missing (using employee_id as initial name).
3. Uploads the image(s) via POST /api/enrollment so an online Kiosk extracts face_embedding.

Uses Python standard library only (no pip packages required).
"""
import argparse
import getpass
import json
import mimetypes
import os
import ssl
import sys
import time
import urllib.error
import urllib.request
import uuid
from pathlib import Path

IMAGE_EXTENSIONS = {".jpg", ".jpeg", ".png", ".webp"}
MAX_IMAGES_PER_USER = 5
GENERIC_NAMES = {
    "img", "image", "photo", "face", "front", "side", "tilt",
    "pic", "picture", "1", "2", "3", "4", "5",
    "employee", "employees", "photos", "images",
}


def collect_employee_images(photos_dir: Path) -> dict[str, list[Path]]:
    """Collect image files grouped by employee_id using the same rules as Kiosk EnrollmentWorker."""
    grouped: dict[str, list[Path]] = {}
    for p in sorted(photos_dir.rglob("*")):
        if not p.is_file() or p.suffix.lower() not in IMAGE_EXTENSIONS:
            continue
        rel_parts = p.relative_to(photos_dir).parts
        if any(part.startswith(".") or part == "processed" for part in rel_parts):
            continue

        clean_stem = p.stem.split("_")[0].strip()
        parent_name = p.parent.name.strip()

        if clean_stem.lower() not in GENERIC_NAMES:
            emp_id = clean_stem
        elif parent_name.lower() not in GENERIC_NAMES and p.parent != photos_dir:
            emp_id = parent_name
        else:
            emp_id = clean_stem

        if emp_id and emp_id.lower() not in GENERIC_NAMES:
            grouped.setdefault(emp_id, []).append(p)

    for emp_id, paths in grouped.items():
        grouped[emp_id] = paths[:MAX_IMAGES_PER_USER]
    return grouped


def build_ssl_context(ca_cert: str | None, insecure: bool) -> ssl.SSLContext | None:
    if insecure:
        ctx = ssl.create_default_context()
        ctx.check_hostname = False
        ctx.verify_mode = ssl.CERT_NONE
        return ctx
    if ca_cert:
        return ssl.create_default_context(cafile=ca_cert)
    return None


def request_json(
    url: str,
    method: str = "GET",
    payload: dict | None = None,
    token: str | None = None,
    ssl_ctx: ssl.SSLContext | None = None,
) -> dict | list:
    headers = {"Accept": "application/json"}
    data = None
    if payload is not None:
        headers["Content-Type"] = "application/json"
        data = json.dumps(payload).encode("utf-8")
    if token:
        headers["Authorization"] = f"Bearer {token}"

    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    with urllib.request.urlopen(req, timeout=30, context=ssl_ctx) as resp:
        body = resp.read().decode("utf-8")
        return json.loads(body) if body else {}


def upload_enrollment(
    url: str,
    user_id: str,
    image_paths: list[Path],
    token: str,
    ssl_ctx: ssl.SSLContext | None = None,
) -> dict:
    boundary = f"----ImportBoundary{uuid.uuid4().hex}"
    chunks: list[bytes] = []

    chunks.append(
        (
            f"--{boundary}\r\n"
            f'Content-Disposition: form-data; name="user_id"\r\n\r\n'
            f"{user_id}\r\n"
        ).encode("utf-8")
    )

    for path in image_paths:
        mime_type = mimetypes.guess_type(path.name)[0] or "image/jpeg"
        file_bytes = path.read_bytes()
        chunks.append(
            (
                f"--{boundary}\r\n"
                f'Content-Disposition: form-data; name="images"; filename="{path.name}"\r\n'
                f"Content-Type: {mime_type}\r\n\r\n"
            ).encode("utf-8")
        )
        chunks.append(file_bytes)
        chunks.append(b"\r\n")

    chunks.append(f"--{boundary}--\r\n".encode("utf-8"))
    body = b"".join(chunks)

    headers = {
        "Authorization": f"Bearer {token}",
        "Content-Type": f"multipart/form-data; boundary={boundary}",
    }
    req = urllib.request.Request(url, data=body, headers=headers, method="POST")
    with urllib.request.urlopen(req, timeout=60, context=ssl_ctx) as resp:
        raw = resp.read().decode("utf-8")
        return json.loads(raw) if raw else {}


def main() -> int:
    parser = argparse.ArgumentParser(
        description="Import <employee_id>.jpg photos into Attendance Server for Kiosk face enrollment."
    )
    parser.add_argument("--dir", required=True, help="Folder containing <employee_id>.jpg files (or <employee_id>/ subfolders)")
    parser.add_argument("--server", required=True, help="Server base URL (e.g. https://attendance.example.com or http://localhost)")
    parser.add_argument("--username", default="admin", help="Admin username (default: admin)")
    parser.add_argument("--password", default="", help="Admin password (prefer ADMIN_PASSWORD env or interactive prompt)")
    parser.add_argument("--name-prefix", default="", help="Optional prefix for auto-created user names (e.g. 'พนักงาน ')")
    parser.add_argument("--department", default="", help="Optional default department for newly created users")
    parser.add_argument("--force", action="store_true", help="Re-upload enrollment even if user already has face embedding")
    parser.add_argument("--delay", type=float, default=0.15, help="Delay in seconds between users (default: 0.15)")
    parser.add_argument("--ca-cert", default="", help="Path to custom CA certificate for internal HTTPS")
    parser.add_argument("--insecure", action="store_true", help="Disable TLS verification (local self-signed dev only)")
    parser.add_argument("--dry-run", action="store_true", help="Preview found files without calling the server")
    args = parser.parse_args()

    photos_dir = Path(args.dir)
    if not photos_dir.is_dir():
        print(f"Error: directory not found: {photos_dir}", file=sys.stderr)
        return 1

    grouped = collect_employee_images(photos_dir)
    if not grouped:
        print(f"No image files ({', '.join(sorted(IMAGE_EXTENSIONS))}) found in {photos_dir}")
        return 1

    print(f"Found {len(grouped)} employee(s) in {photos_dir}")
    if args.dry_run:
        for emp_id, paths in grouped.items():
            names = ", ".join(p.name for p in paths)
            print(f"  [DRY-RUN] employee_id={emp_id} name={args.name_prefix}{emp_id} files=[{names}]")
        return 0

    password = args.password or os.getenv("ADMIN_PASSWORD") or getpass.getpass(f"Password for {args.username}: ")
    base_url = args.server.rstrip("/")
    ssl_ctx = build_ssl_context(args.ca_cert or None, args.insecure)

    try:
        login_res = request_json(
            f"{base_url}/api/auth/login",
            method="POST",
            payload={"username": args.username, "password": password},
            ssl_ctx=ssl_ctx,
        )
        token = login_res["access_token"]
    except Exception as exc:
        print(f"Error logging in to {base_url}: {exc}", file=sys.stderr)
        return 1

    try:
        existing_users = request_json(f"{base_url}/api/users", token=token, ssl_ctx=ssl_ctx)
    except Exception as exc:
        print(f"Error listing existing users: {exc}", file=sys.stderr)
        return 1

    by_emp_id = {
        str(u.get("employee_id", "")).strip(): u
        for u in existing_users
        if u.get("employee_id")
    }

    created_count = 0
    enrolled_count = 0
    skipped_count = 0
    failed_count = 0

    for emp_id, paths in grouped.items():
        try:
            user = by_emp_id.get(emp_id)
            if user is None:
                user_payload = {
                    "employee_id": emp_id,
                    "name": f"{args.name_prefix}{emp_id}",
                    "department": args.department,
                }
                user = request_json(
                    f"{base_url}/api/users",
                    method="POST",
                    payload=user_payload,
                    token=token,
                    ssl_ctx=ssl_ctx,
                )
                created_count += 1
            elif user.get("has_embedding") and not args.force:
                skipped_count += 1
                print(f"  [SKIP] {emp_id} already has face embedding")
                continue

            upload_enrollment(f"{base_url}/api/enrollment", user["id"], paths, token, ssl_ctx=ssl_ctx)
            enrolled_count += 1
            print(f"  [OK] {emp_id} -> user_id={user['id']} ({len(paths)} photo(s))")
        except urllib.error.HTTPError as exc:
            err_body = exc.read().decode("utf-8", errors="replace")
            failed_count += 1
            print(f"  [FAIL] {emp_id}: HTTP {exc.code} {err_body}", file=sys.stderr)
        except Exception as exc:
            failed_count += 1
            print(f"  [FAIL] {emp_id}: {exc}", file=sys.stderr)

        if args.delay > 0:
            time.sleep(args.delay)

    print(
        f"\nDone: created={created_count}, enrolled={enrolled_count}, "
        f"skipped={skipped_count}, failed={failed_count}"
    )
    print("Keep at least one Kiosk online so it claims the enrollment jobs and extracts face embeddings.")
    return 0 if failed_count == 0 else 1


if __name__ == "__main__":
    raise SystemExit(main())
