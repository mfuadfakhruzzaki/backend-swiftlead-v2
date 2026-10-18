<div align="center">

# 🏗️ SwiftLead Backend (v2)
### Autonomous Microclimate Regulation & Industrial ERP for Smart Swiftlet Houses (*Rumah Burung Walet*)

[![Go Version](https://img.shields.io/badge/Go-1.24-00ADD8?style=for-the-badge&logo=go&logoColor=white)](https://golang.org)
[![PostgreSQL](https://img.shields.io/badge/TimescaleDB-PostgreSQL_16-336791?style=for-the-badge&logo=postgresql&logoColor=white)](https://www.timescale.com)
[![MQTT](https://img.shields.io/badge/MQTT-Mosquitto_2.0-660066?style=for-the-badge&logo=eclipsemosquitto&logoColor=white)](https://mosquitto.org)
[![Docker](https://img.shields.io/badge/Docker-Compose_Ready-2496ED?style=for-the-badge&logo=docker&logoColor=white)](https://www.docker.com)
[![Prometheus](https://img.shields.io/badge/Prometheus-Monitoring-E6522C?style=for-the-badge&logo=prometheus&logoColor=white)](https://prometheus.io)
[![Grafana](https://img.shields.io/badge/Grafana-Dashboards-F46800?style=for-the-badge&logo=grafana&logoColor=white)](https://grafana.com)

<p align="center">
  <a href="#-the-problem--domain-context">Why SwiftLead?</a> •
  <a href="#-architecture--data-flow">Architecture</a> •
  <a href="#-engineering-highlights">Engineering Highlights</a> •
  <a href="#-project-structure">Project Structure</a> •
  <a href="#-quick-start">Quick Start</a> •
  <a href="#-api--telemetry-spec">Telemetry Spec</a>
</p>

</div>

---

## 🎯 The Problem & Domain Context

Sarang Burung Walet (*Edible Bird's Nest*) adalah komoditas bernilai tinggi dengan tantangan operasional yang sangat sensitif:
- **Mikroklimat Kritis:** Burung walet hanya bersarang optimal pada suhu ketat **26°C – 29°C** dan kelembaban **85% – 95% RH**. Deviasi kecil dapat menyebabkan anakan mati atau walet migrasi.
- **Bahaya Gas Toksik:** Penumpukan kotoran walet menghasilkan gas **Amonia ($NH_3$)** pekat yang merusak kualitas sarang dan mengusir koloni jika melebihi ambang batas.
- **Pencatatan Panen & Finansial Manual:** Risiko kebocoran hasil panen (*shrinkage*), grading kualitas sarang yang inkonsisten, dan ketiadaan riwayat terpadu antar lantai/gedung RBW.

**SwiftLead v2** hadir sebagai backend terintegrasi: menggabungkan **closed-loop IoT ingestion**, **otomasi aktuator berbasis sensor**, serta **sistem ERP komprehensif** dalam satu arsitektur Go yang tangguh dan terukur.

---

## 🏛️ Architecture & Data Flow

Sistem mengadopsi pola *decoupled asynchronous pipeline*: data sensor diterima via MQTT Broker, diproses oleh background worker Go, disimpan ke TimescaleDB (time-series) & PostgreSQL (relasional), dan di-broadcast secara real-time ke web dashboard via WebSocket.

```mermaid
flowchart TD
    subgraph Edge["📡 IoT Edge Layer (ESP32)"]
        S1["🌡️ Sensor Node (DHT22 / SHT31 / MQ-137)"]
        A1["⚡ Actuator Node (Misting Pumps / Tweeters)"]
    end

    subgraph Broker["🔒 Message Broker"]
        MQTT["Mosquitto MQTT Broker (TLS / mTLS)"]
    end

    subgraph Core["⚙️ SwiftLead Core Backend (Go 1.24)"]
        Ingest["MQTT Ingest Worker"]
        Decision["Closed-Loop Decision & AI Engine"]
        API["REST HTTP / WebSocket Server"]
        WSHub["WebSocket Client Hub"]
    end

    subgraph Storage["💾 Persistence Layer"]
        TSDB[("TimescaleDB\n(Hypertables: Sensor Telemetry)")]
        PG[("PostgreSQL\n(RBW, ERP, Users, Audit)")]
        MinIO[("MinIO S3\n(Photos & Nest Inspection)")]
    end

    subgraph Clients["💻 Presentation & Observability"]
        Web["Web / Mobile Dashboard"]
        Prom["Prometheus Scraper"]
        Graf["Grafana Telemetry Dashboard"]
    end

    %% Flow links
    S1 -->|"Telemetry (JSON / TLS)"| MQTT
    MQTT -->|"Subscribe: telemetry/+" | Ingest
    Ingest -->|"Batch Insert"| TSDB
    Ingest --> Decision
    Decision -->|"Actuation Command"| MQTT
    MQTT -->|"Relay Trigger"| A1

    Decision -->|"Broadcast Alert"| WSHub
    WSHub -->|"WebSocket Stream"| Web
    API <-->|"REST API"| PG
    API <-->|"Attachment Storage"| MinIO
    Web <-->|"HTTPS"| API

    Core -.->|"Expose /metrics"| Prom
    Prom --> Graf
```

---

## 💡 Engineering Highlights

### 1. High-Throughput Time-Series Engine (TimescaleDB)
- Data telemetri jutaan titik sensor dikonversi ke **TimescaleDB Hypertables** dengan partisi waktu otomatis.
- Dilengkapi **Retention Policy** (30 hari raw data, otomatis di-*downsample* ke agregasi per jam untuk analisis historis jangka panjang tanpa degradasi performa query).

### 2. Resilient Ingestion & Concurrency di Go
- Pemisahan *MQTT Ingestion Worker* dan *Database Writer* menggunakan Go Channels ter-buffer (*producer-consumer pattern*) untuk meredam lonjakan (*traffic burst*) dari ratusan sensor node.
- WebSocket Hub dirancang non-blocking dengan mekanisme *client heartbeat (ping/pong)* dan auto-unregister untuk mencegah *goroutine leak*.

### 3. Fail-Safe Closed-Loop Actuation
- Logika kendali pompa pengabut (*misting pump*) dilengkapi *software deadband safety* dan batasan durasi aktif maksimum untuk mencegah *flooding* jika koneksi sensor mendadak terputus.

### 4. Enterprise-Grade Observability
- Native instrumentasi **Prometheus** untuk melacak latensi handler, laju pesan MQTT masuk, memori runtime Go, dan koneksi WebSocket aktif.
- Dashboard **Grafana** *pre-provisioned* siap pakai dalam satu perintah Docker Compose.

---

## 📂 Project Structure

Mengikuti standar tata letak Go modern (**Standard Go Project Layout**):

```text
backend-swiftlead-v2/
├── cmd/
│   ├── api/                 # Entrypoint utama server REST & WebSocket
│   └── seed/                # Seeder database untuk development & testing
├── internal/
│   ├── ai/                  # Logika deteksi anomali sensor & grading sarang
│   ├── app/                 # Lifecycle aplikasi, bootstrapping, & graceful shutdown
│   ├── auth/                # JWT claim parser, role verification, bcrypt hashing
│   ├── config/              # Manajemen env & konfigurasi sistem
│   ├── db/
│   │   └── migrations/      # Migrasi database PostgreSQL + TimescaleDB
│   ├── handlers/            # HTTP controller & handler REST API
│   ├── metrics/             # Metrik exporter Prometheus
│   ├── models/              # Domain entities, struct data, & validation tags
│   ├── mqtt/                # Client Mosquitto, topic subscribers, & publisher
│   ├── repository/          # Layer akses data (database queries & hypertables)
│   ├── router/              # Definisi route HTTP & middleware pipeline
│   ├── services/            # Core business logic (ERP, telemetry analysis, actuation)
│   ├── storage/             # Client adapter MinIO S3
│   └── websocket/           # WebSocket hub & client connection pool
├── pkg/                     # Library bersama (logger, standard response, validator)
├── docker/                  # Konfigurasi Mosquitto, Grafana, Nginx, & Prometheus
├── loadtest/                # Stress & endurance test scripts (k6)
├── docker-compose.yml       # Stack infrastruktur lengkap
└── Makefile                 # Shortcut automasi build, run, test, & migrations
```

---

## 📡 Telemetry & Communication Spec

### Ingest Payload (MQTT)
Node ESP32 mempublikasikan data berkala ke topik `swiftlead/rbw/{rbw_id}/node/{node_id}/telemetry`:

```json
{
  "timestamp": 1740000000,
  "node_id": "NODE-RBW01-FL02-01",
  "sensors": {
    "temperature": 27.4,
    "humidity": 89.2,
    "ammonia_ppm": 2.1,
    "battery_v": 4.12,
    "rssi": -68
  }
}
```

### Real-Time Event Stream (WebSocket)
Klien web/mobile mendengarkan stream event di `ws://localhost:8080/api/v1/ws`:

```json
{
  "event": "TELEMETRY_ALERT",
  "rbw_id": "RBW-001",
  "severity": "WARNING",
  "message": "High ammonia level detected on Floor 2",
  "reading": { "ammonia_ppm": 12.8, "threshold": 10.0 },
  "action_taken": "TRIGGER_EXHAUST_FAN"
}
```

---

## 🚀 Quick Start

### 1. Prerequisites
- [Docker](https://docs.docker.com/get-docker/) & [Docker Compose](https://docs.docker.com/compose/install/)
- [Go 1.24+](https://go.dev/dl/) *(opsional, untuk local bare-metal run)*

### 2. Jalankan Seluruh Stack (One-Liner)
```bash
git clone https://github.com/mfuadfakhruzzaki/backend-swiftlead-v2.git
cd backend-swiftlead-v2

# Jalankan semua service (DB, TimescaleDB, MQTT, MinIO, Grafana, API)
make docker-up
```

### 3. Verifikasi Status
```bash
curl http://localhost:8080/health
# Response: {"status":"healthy","uptime":"..."}
```

---

## 🔌 Default Services & Ports

| Layanan | Port | Default URL | Kredensial Bawaan |
| :--- | :---: | :--- | :--- |
| **REST API Server** | `8080` | `http://localhost:8080` | - |
| **WebSocket Stream** | `8080` | `ws://localhost:8080/api/v1/ws` | JWT Bearer Token |
| **TimescaleDB / PG** | `5432` | `localhost:5432` | `postgres` / `postgres` |
| **Mosquitto MQTT** | `1883` | `tcp://localhost:1883` | Configured via TLS/Users |
| **Grafana Dashboard** | `3000` | `http://localhost:3000` | `admin` / `swiftlet_admin` |
| **Prometheus Metrics**| `9090` | `http://localhost:9090` | - |
| **MinIO Console** | `9001` | `http://localhost:9001` | `minioadmin` / `minioadmin` |

---

## 🧪 Testing & Quality Assurance

```bash
# Jalankan unit & integration test
make test

# Deteksi race conditions pada concurrency goroutine
make test-race

# Uji ketahanan beban tinggi menggunakan k6
k6 run loadtest/stress_test.js
```

---

## 📚 Technical Documentation

- 📖 **[API Documentation](API_DOCUMENTATION.md)** — Spesifikasi endpoint HTTP & WebSocket auth.
- 📡 **[MQTT Hardware Guide](MQTT_HARDWARE_GUIDE.md)** — Skema topic MQTT & contoh firmware ESP32.
- 📮 **[Postman Collection](SwiftLead_v2.postman_collection.json)** & **[Environment](SwiftLead_v2.postman_environment.json)** — Workspace Postman siap import.

---

## 📄 License & Attribution

Copyright (c) 2026 **Muhammad Fuad Fakhruzzaki**. All Rights Reserved.

Repositori ini bersifat **proprietary** dan ditampilkan ke publik secara khusus untuk keperluan **portofolio teknis dan evaluasi showcase**. Dilarang mendistribusikan, memodifikasi, atau menggunakan basis kode ini untuk tujuan komersial tanpa izin tertulis.
