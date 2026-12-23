# SwiftLead Backend v2

API Go untuk memantau mikroklimat rumah burung walet, merekam hasil panen, dan menguji kendali pompa tanpa perangkat fisik.

[Mulai lokal](#quick-start-lokal) · [API](API_DOCUMENTATION.md) · [MQTT](MQTT_HARDWARE_GUIDE.md) · [Integrasi AI](AI_INTEGRATION.md) · [Tes](#pengujian)

## Arsitektur

```mermaid
flowchart LR
  G[Gateway simulator] -->|MQTT QoS 1| B[Mosquitto]
  B --> T[Telemetry service]
  T --> D[(TimescaleDB)]
  T --> W[Owner WebSocket]
  A[REST API] --> D
  T -.-> I[Optional AI]
  I -.-> P[Pump mode guard]
  A --> P
  P -->|Command| B
```

Go/chi menerima telemetri MQTT dari gateway ESP32 dan menyimpan bacaan sensor aktif di hypertable PostgreSQL 16/TimescaleDB. REST dan WebSocket memakai JWT. Broker Mosquitto memerlukan autentikasi. Fitur AI dan penyimpanan objek opsional; tidak ada jadwal retensi/downsampling otomatis. Panel monitoring dan konfigurasi Dokploy lama tidak dijalankan oleh stack ini.

## Quick start lokal

Go 1.24+ (CI 1.27), Docker Compose v2 modern, OpenSSL. Dari clone baru, gunakan direktori tanpa `.env` lama. Jangan timpa secret atau volume yang sudah dipakai.

```sh
umask 077
(test ! -e .env && for key in DB JWT MQTT; do printf 'SERVICE_PASSWORD_64_%s=%s\n' "$key" "$(openssl rand -hex 32)"; done > .env)
docker compose config -q
docker compose up -d --build --wait
curl -fsS http://127.0.0.1:8080/health
curl -fsS http://127.0.0.1:8080/ready
```

`/health` → 200 teks `OK`; `/ready` → 200 `{"status":"ready"}` atau 503. Hanya HTTP loopback yang dipublikasikan. `docker compose down` mempertahankan data. Migrasi berjalan saat startup tanpa akun bawaan. Daftar akun uji melalui `/api/v1/auth/register`, kemudian login. Untuk admin baru, jalankan `go run ./cmd/seed` dengan `POSTGRES_DSN`, `SEED_ADMIN_EMAIL`, `SEED_ADMIN_PASSWORD` privat (minimal 16 karakter kuat). Tinjau dan rotasi seed lama di instalasi yang sudah ada. Jangan gunakan skrip deploy/test historis pada layanan aktif.

Untuk menjalankan biner di luar Compose, tetapkan `POSTGRES_DSN`, `JWT_SECRET` (≥32 karakter), `MQTT_BROKER`, `MQTT_USERNAME` dan `MQTT_PASSWORD`. `MINIO_ENDPOINT`, `MINIO_ACCESS_KEY`, `MINIO_SECRET_KEY` harus lengkap atau semuanya kosong (upload 503); bucket tidak otomatis dibuka ke publik. `AI_ENGINE_ENABLED=false` secara default. Compose Coolify terpisah (`docker-compose.coolify.yml`), tanpa port host atau domain; sediakan tiga variabel SERVICE_PASSWORD privat dan unik lewat Coolify, gunakan nilai aman untuk URL.

## Kontrak dan batas

`swiftlead/tel/02:00:00:00:00:01` (°C, % RH, ppm NH3, dBm, Unix detik):

```json
{"esp32_uid":"02:00:00:00:00:01","temp":28.50,"rh":75.20,"nh3":0.15,"rssi":-62,"timestamp":1798060000,"seq":123}
```

Gunakan timestamp saat ini saat simulasi. Pasang `Authorization: Bearer <jwt>` saat upgrade `/api/v1/ws`. Event `sensor_reading` berisi `data.sensor_id`, `data.value`, `data.recorded_at`; beberapa JSON dapat dipisah newline. Publikasi `swiftlead/cmd/pump/set` berisi `{"action":"sprayer_set","value":1}`. Ubah mode via PATCH `/api/v1/nodes/{node_id}/pump/mode` (`{"auto_mode":false}`) sebelum kontrol manual. Satu broker per lokasi: topik kendali bersama; hanya satu pompa aktif didukung. Jangan hubungkan ke perangkat nyata. Timer dalam memori tidak bertahan setelah restart; sinkronisasi mengirim OFF. PUBACK bukan feedback perangkat. Bukan deployment multi-tenant publik.

## Pengujian

```sh
go test ./...
go test -race ./...
go vet ./...
go build -o bin/api ./cmd/api
```

Simulasi integrasi menggunakan stack sementara tersendiri (`docker-compose.test.yml` di atas Compose lokal, DB tmpfs, stub AI deterministik). Lihat workflow `simulation.yml` untuk perintah lengkap. Tidak memerlukan endpoint luar atau kredensial produksi.

## Diagnostik

| Gejala | Periksa |
|---|---|
| `/health` 200 dan `/ready` 503 | Cek DB, izin subscribe broker dan inisialisasi storage bila aktif. Jangan menganggap liveness sebagai readiness. |
| 409 saat mendaftarkan node | MAC aktif harus unik lintas lokasi, walau berbeda kapital atau titik dua. Kode node juga unik dalam satu lokasi. |
| 409 saat memberi perintah | Mode AI menolak kontrol manual. Ubah mode secara eksplisit, bukan dengan mengirim perintah dua kali. |
| WebSocket tidak mengirim data | Periksa token, origin yang diizinkan, kepemilikan lokasi dan sensor aktif. |
| Migrasi 012 gagal | Hentikan upgrade; identifikasi duplikasi UID aktif di salinan data. Backup dan rekonsiliasi dengan pemilik; jangan menghapus record otomatis. |

## Upgrade dan CI

Jangan memakai data produksi untuk simulasi. Ambil backup yang bisa dipulihkan sebelum migrasi. `docker-compose.prod.yml` adalah konfigurasi Dokploy historis, bukan konfigurasi lab. Broker lama kini privat dan membutuhkan `MQTT_PASSWORD` terpisah. Jangan memakai ulang volume lama tanpa meninjau pengguna dan versi database. PR menjalankan tes, build dan simulasi; periksa workflow lama untuk trigger image/SSH sebelum merge.

## 📚 Technical Documentation

- 📖 **[API Documentation](API_DOCUMENTATION.md)** — Spesifikasi endpoint HTTP & WebSocket auth.
- 📡 **[MQTT Hardware Guide](MQTT_HARDWARE_GUIDE.md)** — Skema topic MQTT & contoh firmware ESP32.
- 📮 **[Postman Collection](SwiftLead_v2.postman_collection.json)** & **[Environment](SwiftLead_v2.postman_environment.json)** — Workspace Postman siap import.

---

## 📄 License & Attribution

Copyright (c) 2026 **Muhammad Fuad Fakhruzzaki**. All Rights Reserved.

Repositori ini bersifat **proprietary** dan ditampilkan ke publik secara khusus untuk keperluan **portofolio teknis dan evaluasi showcase**. Dilarang mendistribusikan, memodifikasi, atau menggunakan basis kode ini untuk tujuan komersial tanpa izin tertulis.
