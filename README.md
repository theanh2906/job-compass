# Job Compass

Ứng dụng quản lý việc làm toàn cầu, Kanban Pipeline, Bộ hồ sơ ứng tuyển (Application Kit), Auto-Scraper đa nguồn ATS và Link Health Checker — đóng gói 1 binary Go + SQLite (WAL) + Web UI nhúng (0-CDN).

---

## 1. Chạy nhanh trên máy (Local Quickstart)

```powershell
# Tạo file cấu hình từ mẫu (không commit .env)
Copy-Item .env.example .env

# Chạy server trên http://127.0.0.1:4280
$env:PORT = "4280"
$env:JC_SQLITE_FILE = ".\data\job_compass.db"
$env:JC_SESSION_SECRET = "dev-local-session-secret-change-me"
go run ./cmd/job-compass
```

- Lần đầu mở `http://127.0.0.1:4280`, hoàn tất màn hình **Initial Setup** (hoặc cấu hình `JC_ADMIN_EMAIL` / `JC_ADMIN_PASSWORD` trong `.env`).
- Kiểm tra sức khỏe server: `GET /api/v1/health`.

---

## 2. Triển khai VPS với Docker & Traefik

Cấu hình mặc định khớp với hạ tầng `deploymenthub_proxy` + Traefik Cloudflare DNS challenge:

```bash
cp .env.example .env
# Điền JC_ADMIN_EMAIL, JC_ADMIN_PASSWORD, JC_SESSION_SECRET thật trong .env
docker compose up -d --build
```

- Domain mặc định: `${JC_DOMAIN:-jobs.bennasolutions.com}` (HTTPS qua entrypoint `websecure`, `certresolver=cloudflare`, wildcard `*.bennasolutions.com`).
- Dữ liệu SQLite được lưu bền vững trong volume `job_compass_data` mount vào `/data/job_compass.db`.
- Container chạy bằng non-root user `jc` (`uid 10001`) và có sẵn `HEALTHCHECK` tới `http://127.0.0.1:4280/api/v1/health`.

---

## 3. Xác thực tài khoản & REST API

Job Compass sử dụng **duy nhất xác thực tài khoản + HttpOnly cookie (`jc_session`)** (không dùng API token). Với script tự động hóa, đăng nhập qua `POST /api/v1/auth/login` để lấy session cookie:

```bash
curl -c cookies.txt -H "Content-Type: application/json" \
  -d '{"email":"admin@example.com","password":"<your-password>"}' \
  http://127.0.0.1:4280/api/v1/auth/login

curl -b cookies.txt http://127.0.0.1:4280/api/v1/jobs
```

Các endpoint chính:
- `GET  /api/v1/health` — Kiểm tra trạng thái service (public).
- `POST /api/v1/auth/login` — Đăng nhập lấy cookie phiên `jc_session`.
- `POST /api/v1/jobs/import` — Import danh sách job từ JSON hoặc `window.NZ_JOBS = [...]` (`rawJs`).
- `POST /api/v1/jobs/check-all` — Chạy Link Health Checker (phát hiện ZEIL `__NEXT_DATA__`, Ashby `isListed`, SmartRecruiters, Greenhouse, Lever, Workable, HTTP 404/410 & closed phrases).
- `POST /api/v1/kits/import-markdown` — Import Application Kits từ Markdown (`cover_letter`, `cv`, `screening_qa`).
- `POST /api/v1/sources/sync-all` — Đồng bộ job từ các nguồn ATS (`ashby`, `greenhouse`, `lever`, `smartrecruiters`, `remotive`, `json_url`).

---

## 4. Import dữ liệu seed `JOB-NZ-1` bằng PowerShell 7

Script `scripts/import-nz-seed.ps1` (`#Requires -Version 7`) đọc trực tiếp 3 file seed local (`jobs-data.js`, `cover-letters-nz.md`, `screening-answers-nz.md`), đăng nhập bằng tài khoản admin (session cookie `jc_session`) và đẩy lên API của Job Compass:

```powershell
# Chạy thử (DryRun) để kiểm tra số lượng job/markdown trước khi gửi
pwsh -NoProfile -File .\scripts\import-nz-seed.ps1 -DryRun

# Import thật vào server đang chạy (dùng email/password admin)
$env:JC_ADMIN_EMAIL = "admin@example.com"
$env:JC_ADMIN_PASSWORD = "<your-password>"
pwsh -NoProfile -File .\scripts\import-nz-seed.ps1 -BaseUrl "https://jobs.bennasolutions.com"
```

Tham số hỗ trợ:
- `-BaseUrl`: URL server Job Compass (mặc định `http://127.0.0.1:4280`).
- `-Email` / `-Password`: Tài khoản admin (mặc định đọc từ `$env:JC_ADMIN_EMAIL` / `$env:JC_ADMIN_PASSWORD`).
- `-SeedDir`: Thư mục chứa `jobs-data.js`, `cover-letters-nz.md`, `screening-answers-nz.md` (mặc định `E:\ScrumDrive\orchestration\JOB-NZ-1`).
- `-DryRun` / `-WhatIf`: Kiểm tra payload và hiển thị tóm tắt mà không thực hiện ghi dữ liệu.

---

## 5. Kiểm thử cục bộ (Local Tests)

```powershell
go vet ./...
go test -count=1 ./...
```
