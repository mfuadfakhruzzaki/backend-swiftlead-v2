# AI service integration contract

This repository contains an HTTP **client**, not trained models or a production inference server. `scripts/ai_stub.py` implements three deterministic test endpoints on the disposable Compose network. Its decisions are not evidence of model quality. Normal Compose and Coolify have AI disabled. Source of truth: [client](internal/ai/client.go), [wire types](internal/ai/types.go), [ingestion](internal/services/telemetry_service.go) and [contract tests](internal/ai/contract_test.go).

## Wire protocol

JSON over HTTP on a private network, `Content-Type: application/json`. Use 2xx responses without redirects. Do not include `/api/v1` in `AI_ENGINE_URL`. Date-time fields are RFC 3339 unless marked Unix seconds. `?` below denotes an optional property. Every real service version must pass these checks before connecting to the backend.

| Method and path | Request | Response consumed by Go |
|---|---|---|
| `GET /health` | none | `status` string, optional `version`; implement readiness for loaded models, not just process liveness |
| `POST /v1/anomaly-detect` | `sensor_id`, `sensor_type` (`temp`, `humid`, `ammonia`), `rbw_id`, `node_id`, `recorded_at`, numeric `value` | boolean `is_anomaly`, `score` number, `reason?` string |
| `POST /v1/push-reading` | `node_id`, `temperature_c`, `humidity_rh`, `nh3_ppm`, `timestamp?` (Unix seconds) | 2xx acknowledgement; no body parsed |
| `POST /v2/decide` | `node_id`, `temperature_c`, `humidity_rh`, `nh3_ppm`, `use_buffer` boolean | `grade`, `probabilities` map of class → number, **explicit boolean** `sprayer_on`, `sprayer_reason`, `anomaly.verdict` (`normal` or `anomaly`). Diagnostics: `used_thresholds`, `buffer_stats`, `features_used`, `note`. |
| `POST /v1/recommend-pump-action` | `node_id`, `rbw_id?`, `current_temp`, `current_humid`, `current_ammonia?`, `pump_currently_on`, `use_ml` (client sends true) | `action` = `turn_on`, `turn_off` or `keep_current`, `reason`, `confidence`, `engine`, `recommended_duration_minutes?` integer or `recommended_duration_seconds?` number. Minutes win if both present. Advisory only. |
| `POST /v1/predict-nest-grade` | `rbw_id`, `node_id?`, `floor_no`, `nests_count`, `weight_kg`, `avg_temp_7days?`, `avg_humid_7days?`, `avg_ammonia_7days?`, `days_since_last_harvest?` | `predicted_grade`, `confidence`, `recommendation`, optional `factors`, `predicted_at`. Mappings: bagus → good, sedang → medium, buruk → poor. |

Example decision input (not an actuator command):

```json
{"node_id":"demo-nest","temperature_c":28.5,"humidity_rh":75.2,"nh3_ppm":0.15,"use_buffer":true}
```

Example decision output (synthetic):

```json
{"grade":"bagus","probabilities":{"bagus":0.9,"sedang":0.08,"buruk":0.02},"sprayer_on":false,"sprayer_reason":"simulation only","anomaly":{"verdict":"normal"}}
```

The client uses `°C`, percent relative humidity (not a fraction), and ppm. Store buffers by node, not globally. Confirm tenant separation, window length, timestamp ordering, warm-up, duplicate handling, missing values and units against training data. The Go client describes a one-hour rolling buffer; this is not a verified training specification. Optional measurements and zero-valued inputs must not silently become trained features without an agreed missing-data policy.

## Runtime and failure behavior

- Use `AI_ENGINE_ENABLED=true`, `AI_ENGINE_URL=http://ai:8000` **only** on a dedicated isolated Compose network (otherwise a verified HTTPS service), `AI_ENGINE_TIMEOUT=5` seconds initially. Neither the public application domain nor host loopback is a container-to-container AI URL. No API token is currently attached. A service requiring authentication needs a reviewed client change or authenticated private proxy; never put credentials in the URL.
- Provide the real image by immutable digest with CPU architecture matching the target, a private network, health probe, bounded memory/CPU, restart/log limits and no host ports. Do not add the test overlay to production. Model files and secrets must not enter Git or Docker build context.
- Per-sensor anomaly detection is synchronous inside the MQTT handler's 10-second budget. Multiple requests can exhaust that budget: measure p95/p99 across a full packet. Buffer push plus decision run in a separate 30-second context. HTTP errors can result in degraded output: anomaly defaults to false, grade/analysis can use thresholds, and recommendation can return OFF with confidence zero. These are not real inferences. Push failures are logged, not retried. A missing or invalid real-time decision must not issue a command. API readiness does not establish model readiness.
- Actuation uses the real-time decision, not the advisory route. Enabling AI while an eligible pump is in auto mode **can send commands**. Use a separate simulation broker and no physical peers. Validate manual blocking, explicit OFF, stale samples, broker reconnect, timeouts and shutdown. Keep `PUMP_AUTO_OFF_SECONDS` finite and positive (default 300). No hardware acknowledgment or multi-site addressing exists. For rollout, require an independent hardware fail-safe and a non-actuating shadow evaluation first.

## Handoff required from the model owner

1. Versioned service image, dependency lock, runtime platform/accelerator requirements, memory estimate, readiness definition and allowed access method.
2. Versioned weights or rules for anomaly, quality grading, pump decisions and combined inference; training feature order, scalers/encoders, label mapping, calibration and thresholds. Supply manifest, checksums, provenance, license and rollback digest. The client does not specify file names, formats, model family or whether a GPU is required.
3. Approved non-sensitive golden cases with expected classes, probability tolerances, no-data behavior, known limitations, acceptable false-positive rates and safety limits. Validate all six contracts and log versioned metrics on an isolated network.
4. Rollback: stop automatic decisions, keep hardware isolated, restore `AI_ENGINE_ENABLED=false`, redeploy the previously tested image through the same manager, verify DB/MQTT and check desired versus observed state independently. Disabling AI is not a physical emergency stop.
