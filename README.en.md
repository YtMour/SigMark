<div align="center">

<img src="assets/banner.webp" alt="SigMark banner" width="100%">

<h1><img src="assets/icon.webp" alt="SigMark icon" width="34" valign="middle"> SigMark</h1>

<p><strong>Android device inspection &amp; ROM acceptance toolkit</strong></p>

<p><a href="README.md">中文</a> · <a href="docs/ARCHITECTURE.md">Architecture</a> · <a href="docs/HANDOFF.md">Current status</a> · <a href="#documentation-map">Documentation map</a></p>

<p>
<img alt="License" src="https://img.shields.io/badge/License-Apache_2.0-3DA639?style=flat-square&logo=apache&logoColor=white">
<img alt="App version" src="https://img.shields.io/badge/App-1.39.0-7FE0C4?style=flat-square&labelColor=0B1418">
<img alt="Android 8.0+ (API 26)" src="https://img.shields.io/badge/Android-8.0%2B-3DDC84?style=flat-square&logo=android&logoColor=white">
<img alt="Field set" src="https://img.shields.io/badge/LAN%20field%20set-34-7FE0C4?style=flat-square&labelColor=0B1418">
<img alt="Docs" src="https://img.shields.io/badge/docs-54%20pages-4B5563?style=flat-square">
</p>

<p>
<img alt="Kotlin" src="https://img.shields.io/badge/Kotlin-2.2.20-7F52FF?style=flat-square&logo=kotlin&logoColor=white">
<img alt="Compose" src="https://img.shields.io/badge/Jetpack%20Compose-BOM%202025.10-4285F4?style=flat-square&logo=jetpackcompose&logoColor=white">
<img alt="Go" src="https://img.shields.io/badge/Go-1.25-00ADD8?style=flat-square&logo=go&logoColor=white">
<img alt="PostgreSQL" src="https://img.shields.io/badge/PostgreSQL-17-4169E1?style=flat-square&logo=postgresql&logoColor=white">
<img alt="React" src="https://img.shields.io/badge/React-19-61DAFB?style=flat-square&logo=react&logoColor=black">
<img alt="Docker" src="https://img.shields.io/badge/Docker%20Compose-ready-2496ED?style=flat-square&logo=docker&logoColor=white">
</p>

</div>

> **In one line**: turn "what the device **claims** to be", "what we **actually read**", and "can that gap be reproduced" into a reviewable, archivable, re-testable evidence package — not a true/false verdict.

<p align="center">
<img src="assets/screenshot-app.webp" alt="App home screen" width="340"><br>
<sub><b>App · capture and local judgement</b> — ~290 readings across 12 categories, each with its source and status; conclusion and basis on one screen, restrictions kept apart from anomalies.</sub>
</p>

<p align="center"><sub>Real capture from a physical test device, with the status and navigation bars cropped out; no addresses, serials or accounts.</sub></p>

---

## What it is

SigMark is an **app-perspective Android device inspection tool** with a **self-hosted LAN backend** for archiving and review.

On the phone it reads a dozen categories of system, kernel, hardware, network and security parameters **using only ordinary third-party app permissions**, and stores every reading together with its **source, status and capture time**. The user picks a report and uploads it; the backend then **re-derives the judgement independently** from the archived data and returns an expandable, exportable evidence chain.

It started from a concrete question: **on a phone modified by a device-spoofing tool, which values can be rewritten and which cannot?** That capability is now a general tool — routine self-checks, pre/post-flash ROM regression, second-hand device inspection, and fleet inventory.

<p align="center"><img src="assets/evidence-channels.webp" alt="Independent observation channels" width="85%"></p>

## Why it exists

Almost every layer that reports "device identity" on Android can be rewritten, and the rewriter rewrites the **same layer**. Comparing `Build.MODEL` with `ro.product.device` only tells you the rewrite is *self-consistent*.

| Naive reading | What SigMark does instead |
| --- | --- |
| Matching model/device strings ⇒ "genuine device" | Synonym checks only prove the rewrite is complete. They **never** assert physical hardware, and nothing here is called a "verification pass" |
| Node unreadable ⇒ "the value does not exist" | `RESTRICTED` (explicitly denied) is kept separate from `UNAVAILABLE`, `ERROR` and `NOT_ARCHIVED`. "Cannot read" is never written as "absent" |
| One conflicting channel ⇒ verdict | Beyond declared properties there are at least five **independent** channel families (`/proc/cpuinfo` microarchitecture, multiple memory accounts, EGL GPU string, RRO overlay build artifacts, kernel-written `cpu_capacity` and `CmaTotal`). A conflict only asks you to check the test conditions — it does **not** declare the device fake |
| Screenshots as evidence | Every reading carries `source`, `status`, `time`; reports are re-testable, comparable and exportable, and old reports are never rewritten by new rules |

Hence the sentence that repeats throughout this project: **give evidence, not a verdict.**

## Core capabilities

| Capability | Detail |
| --- | --- |
| **On-device capture** | One tap, ~290 readings across 12 categories: system/firmware, kernel/CPU, memory/storage, display, battery, sensors, network & Wi-Fi, mobile radio, security & environment, apps & permissions, camera/audio/peripherals, platform capabilities |
| **Status semantics** | Four states per reading — `AVAILABLE` / `RESTRICTED` / `UNAVAILABLE` / `ERROR` — plus a source note; filter to non-available items, tap for the basis, long-press to copy |
| **Independent channels** | Beyond declared properties: CPU microarchitecture signatures, multiple memory accounts, GPU driver string, RRO overlay codenames, `cpu_capacity` weights, `CmaTotal` pool |
| **On-device judgement** | The home screen states the conclusion *and* the basis, separating "handle first" from "needs checking"; restricted items are never described as anomalies |
| **Manual upload** | Capture and upload are decoupled: capture offline, then pick a report by time/network, preview the fields, and only then send |
| **Archive & review** | A report is checked on arrival; repository overview, device dossiers, identity distribution, field coverage, trash, batch export |
| **Regression** | Named baselines, re-test with a new sample, diff export; post-flash comparison of per-device change, missing values and restriction reasons |
| **Evidence package** | Per-report, signable and offline-verifiable JSON package including field provenance, judgement basis and versions |
| **Read-only API / MCP** | Read-only endpoints plus a stdio MCP server so scripts and agents can use the archive |

## How it works

```mermaid
flowchart LR
    A["📱 App<br/>app permissions only<br/>capture + local judgement"] -->|"user previews,<br/>then confirms upload"| B["🛡️ Go backend<br/>field-set validation<br/>independent recompute"]
    B --> C[("🐘 PostgreSQL<br/>reports / assets / ledger")]
    C --> D["🖥️ Web console<br/>dossiers · diff · evidence"]
    C --> E["🤖 Read-only API / MCP<br/>for scripts and agents"]
    D -.->|"re-test suggestions"| A
```

1. **Capture (device)** — modular collectors read `Build`, `Settings`, `ActivityManager`, `SensorManager`, `/proc`, `/sys`, EGL and `getprop`. An unreadable node is a **status with a reason**, not a crash.
2. **Local judgement (device)** — pairwise synonym comparison plus the independent channels produce the "security check" items, each expandable to the fields it used.
3. **Upload (user's decision)** — reports live in a device-local shelf; sending requires an explicit choice and confirmation that shows destination, item count and asset linking.
4. **Archive & recompute (server)** — the backend validates by `fieldSetVersion` and **recomputes independently**; a version mismatch rejects the whole report instead of guessing.
5. **Read & export (browser)** — the console aggregates by asset and shows history, identity distribution, coverage and evidence packages.

<p align="center"><img src="assets/data-flow.webp" alt="Data flow" width="80%"></p>

## Tech stack

**Android client**

<p>
<img alt="Kotlin" src="https://img.shields.io/badge/Kotlin-2.2.20-7F52FF?style=flat-square&logo=kotlin&logoColor=white">
<img alt="AGP" src="https://img.shields.io/badge/AGP-8.12.3-02303A?style=flat-square&logo=gradle&logoColor=white">
<img alt="Compose BOM" src="https://img.shields.io/badge/Compose%20BOM-2025.10.00-4285F4?style=flat-square&logo=jetpackcompose&logoColor=white">
<img alt="Material 3" src="https://img.shields.io/badge/Material%203-757575?style=flat-square&logo=materialdesign&logoColor=white">
<img alt="Coroutines" src="https://img.shields.io/badge/Coroutines-1.10.2-6E4BFF?style=flat-square">
<img alt="minSdk" src="https://img.shields.io/badge/minSdk-26-3DDC84?style=flat-square&logo=android&logoColor=white">
<img alt="targetSdk" src="https://img.shields.io/badge/targetSdk-34-3DDC84?style=flat-square&logo=android&logoColor=white">
<img alt="compileSdk" src="https://img.shields.io/badge/compileSdk-36-3DDC84?style=flat-square&logo=android&logoColor=white">
<img alt="JDK" src="https://img.shields.io/badge/JDK-17-007396?style=flat-square&logo=openjdk&logoColor=white">
</p>

**Self-hosted backend**

<p>
<img alt="Go" src="https://img.shields.io/badge/Go-1.25-00ADD8?style=flat-square&logo=go&logoColor=white">
<img alt="chi" src="https://img.shields.io/badge/chi-v5.2.3-00ADD8?style=flat-square">
<img alt="pgx" src="https://img.shields.io/badge/pgx-v5.7.6-336791?style=flat-square&logo=postgresql&logoColor=white">
<img alt="PostgreSQL" src="https://img.shields.io/badge/PostgreSQL-17-4169E1?style=flat-square&logo=postgresql&logoColor=white">
<img alt="JSON API" src="https://img.shields.io/badge/API-REST%20%2B%20JSON-4B5563?style=flat-square&logo=json&logoColor=white">
<img alt="MCP" src="https://img.shields.io/badge/MCP-stdio%20server-8B5CF6?style=flat-square">
<img alt="CGO disabled" src="https://img.shields.io/badge/CGO-disabled-00ADD8?style=flat-square&logo=go&logoColor=white">
</p>

**Web console**

<p>
<img alt="React" src="https://img.shields.io/badge/React-19.1-61DAFB?style=flat-square&logo=react&logoColor=black">
<img alt="TypeScript" src="https://img.shields.io/badge/TypeScript-5.9-3178C6?style=flat-square&logo=typescript&logoColor=white">
<img alt="Vite" src="https://img.shields.io/badge/Vite-7.3-646CFF?style=flat-square&logo=vite&logoColor=white">
<img alt="Tailwind" src="https://img.shields.io/badge/Tailwind%20CSS-4.3-06B6D4?style=flat-square&logo=tailwindcss&logoColor=white">
<img alt="Radix" src="https://img.shields.io/badge/Radix%20UI-popover-161618?style=flat-square">
<img alt="lucide" src="https://img.shields.io/badge/lucide--react-1.79-F56565?style=flat-square">
</p>

**Engineering & verification**

<p>
<img alt="Gradle" src="https://img.shields.io/badge/Gradle-wrapper-02303A?style=flat-square&logo=gradle&logoColor=white">
<img alt="Docker" src="https://img.shields.io/badge/Docker-3--stage%20build-2496ED?style=flat-square&logo=docker&logoColor=white">
<img alt="Compose" src="https://img.shields.io/badge/Docker%20Compose-2%20services-2496ED?style=flat-square&logo=docker&logoColor=white">
<img alt="Playwright" src="https://img.shields.io/badge/Playwright-1.65-2EAD33?style=flat-square&logo=playwright&logoColor=white">
<img alt="Go tests" src="https://img.shields.io/badge/Go%20tests-204%20files-00ADD8?style=flat-square&logo=go&logoColor=white">
<img alt="Kotlin tests" src="https://img.shields.io/badge/Kotlin%20unit%20tests-47%20files-7F52FF?style=flat-square&logo=kotlin&logoColor=white">
<img alt="Web tests" src="https://img.shields.io/badge/Web%20tests-47%20files-3178C6?style=flat-square&logo=typescript&logoColor=white">
</p>

## Quick start

**Requirements**: JDK 17+, Android SDK Platform 36, Go 1.25+, Node 20+, Docker (for the backend).

### 1. Build the app

```powershell
.\gradlew.bat :app:assembleDebug :app:testDebugUnitTest
```

The APK lands in `app/build/outputs/apk/debug/app-debug.apk`. Use `.\gradlew.bat` on Windows and `./gradlew` elsewhere.

> **Debug builds must be given the backend origin explicitly.** Without it the LAN path fails
> **silently** — buttons work, reports are produced, and no request is ever sent:
>
> ```powershell
> .\gradlew.bat :app:assembleDebug -PSIGMARK_LAN_URL=http://127.0.0.1:48272
> ```

### 2. Start the backend

```bash
cd backend
cp .env.example .env      # DB_PASSWORD / ADMIN_TOKEN / LAN_BIND
docker compose up -d --build
curl http://<LAN_BIND>:48272/healthz
curl http://<LAN_BIND>:48272/readyz    # reports fieldSet / dictionaryVersion
```

### 3. Run the tests

```bash
# Go: 204 test files — contracts, length limits, route placement
(cd backend && go test ./...)

# Console unit tests
(cd backend/web && npm ci && npm test)

# Browser regression against a real deployment (system Chrome, no bundled Chromium)
(cd backend/web && npm run qa)
```

### 4. Publish to the build center

The in-app updater reads the build center's published artifact — **not** whatever sits in `app/build/`:

```bash
cd backend
python -B scripts/build_worker.py import-apk <absolute apk path> \
  --origin http://<LAN_BIND>:<LAN_PORT> --name "<version> <one line>" --publish
```

> **Upgrade the server first, ship the app second.** A report whose `fieldSetVersion` exceeds
> the server's compiled-in `latestFieldSet` is rejected with HTTP 400, so an old server plus a
> new app fails *every* report, while the reverse is safe. See [install order](docs/INSTALL-ORDER.md).

## FAQ

**Uploads keep failing with "report did not pass validation".**
Compare the app's field set with `latestFieldSet` / `dictionaryVersion` from `GET /api/admin/field-dictionary` first, then check whether the report's `capturedAt` is out of range, and only then suspect the device clock. On a field-set mismatch the backend rejects the **whole** report rather than accepting it field by field.

**Every button works but the backend never receives a report.**
Check that the debug build was given `-PSIGMARK_LAN_URL`. Without it `BuildConfig.LAN_ORIGIN` is an empty string and the entire LAN path fails **silently**: buttons work, reports are generated, no request is ever sent, and nothing is logged.

**A field shows as restricted — is that a bug?**
No. `RESTRICTED` means the path exists but SELinux or permissions deny this app; recording the `errno` is the correct behaviour. Reporting it as "absent" is the bug (that is exactly the real defect fixed in 1.21.2).

**A measured channel conflicts with the declaration — is the device fake?**
No. A conflict only means the test conditions need checking: reflashing, virtualisation and model spoofing all produce the same picture. SigMark provides evidence, never a verdict.

## Status semantics and boundaries

| Status | Meaning |
| --- | --- |
| `AVAILABLE` | A valid value was read |
| `RESTRICTED` | The path/property exists but this app is denied by policy (carries `errno`) |
| `UNAVAILABLE` | Not reported by the system, or absent on this ROM |
| `ERROR` | The read itself failed |
| `NOT_ARCHIVED` | The backend found a missing row; **not** a capture status written by the app |

**What this project deliberately does not do:**

- No "genuine / fake" score and no anti-fraud verdict; a conflicting channel only asks you to check test conditions.
- No ADB, root or privileged readings passed off as app-visible values; the three observers are listed side by side and never fill each other's gaps.
- No device-unique identifiers; no serial numbers, accounts, raw IPs, gateways or DNS hostnames are uploaded.
- No automatic upload and no background collection; granting a permission and sending a report are separate actions.
- No coverage promise: readability varies with ROM, kernel and SELinux policy, and restricted items are recorded as such rather than filled in.

## Privacy

Capture happens **entirely on the device**. Reports contain build information plus whatever carrier/wireless parameters are available, and leave the phone only after the user confirms the preview and chooses a destination; field keys, sources and detailed reasons stay in expandable details and exports.

The backend is **self-hosted on a private LAN**: it accepts only the minimised payload the user approved, runs as non-root (uid 65532) with a `read_only` root filesystem and `cap_drop: [ALL]`. The fact that LAN transport is plain HTTP is stated on the app's upload confirmation screen.

Details: [network diagnostics & privacy](docs/NETWORK-DIAGNOSTICS.md), [LAN pilot](docs/LAN-PILOT.md), [transparency log](docs/TRANSPARENCY-LOG.md).

## Version status

| Layer | Current | Source of truth |
| --- | --- | --- |
| App | **1.39.0 (86)**, Android 8.0 / API 26+ | [`app/build.gradle.kts`](app/build.gradle.kts) |
| LAN protocol | field set **34**, dictionary `sigmark-lan-fields/25`, **246** fixed keys, ceiling **270** per report | [`field_dictionary.go`](backend/cmd/sigmark/field_dictionary.go), [`protocol.go`](backend/cmd/sigmark/protocol.go) |
| Rules | `sigmark-score/10`, `sigmark-profile/10`, `sigmark-identity/2` | [`score.go`](backend/cmd/sigmark/score.go), [`device_profile.go`](backend/cmd/sigmark/device_profile.go) |
| Published build | `1.39.0` (release-signed), 8 300 105 B, `sha256=4ea61a57…`, `signerSha256=e424900e…` | `GET /api/downloads/current` |
| Device samples | Pixel 6 (spoofed) and Xiaomi MI 8 (stock, API 29) | [device validation](docs/DEVICE-VALIDATION.md) |

> Per-release history lives in [release notes](docs/RELEASE-NOTES.md); the verified/unverified boundary is in the [handoff page](docs/HANDOFF.md). Treat numbers here as documentation, not telemetry — the build config and `/readyz` win.

## Repository layout

```text
SigMark/
├── app/                      # Android client (Kotlin + Compose)
│   └── src/main/java/com/sigmark/app/
│       ├── collector/        # readers: SafeReader, /proc, /sys, EGL, property snapshot
│       ├── security/         # local judgement: identity/hardware consistency, special access
│       ├── lan/              # LAN report, field projection, report shelf, upload
│       └── model/            # data model
├── backend/                  # self-hosted backend (Go + PostgreSQL + React)
│   ├── cmd/sigmark/          # HTTP server, protocol validation, rules, evidence packages
│   ├── cmd/sigmark-mcp/      # stdio MCP server (read-only)
│   ├── web/                  # console (React 19 + Vite + Tailwind)
│   ├── scripts/              # build center, e2e/security/load, QA scripts
│   └── compose.yaml          # db + api
├── docs/                     # 54 design and acceptance documents
├── assets/                   # README artwork (WebP)
└── tools/                    # standalone observation scripts
```

## Documentation map

| Topic | Document |
| --- | --- |
| Architecture & data contracts | [ARCHITECTURE](docs/ARCHITECTURE.md) |
| Current state / handoff (**read first**) | [HANDOFF](docs/HANDOFF.md) |
| Roadmap & priorities | [ROADMAP](docs/ROADMAP.md) |
| Field-by-field capture reference | [FRAMEWORK-DIAGNOSTICS](docs/FRAMEWORK-DIAGNOSTICS.md) |
| Security evidence & judgement basis | [SECURITY-EVIDENCE](docs/SECURITY-EVIDENCE.md) |
| Real-device validation log | [DEVICE-VALIDATION](docs/DEVICE-VALIDATION.md) |
| LAN deployment & API | [LAN-PILOT](docs/LAN-PILOT.md) |
| Backend & console | [BACKEND-DESIGN](docs/BACKEND-DESIGN.md) · [WORKSPACE-UI](docs/WORKSPACE-UI.md) |
| Regression & comparison | [REGRESSION-WORKFLOW](docs/REGRESSION-WORKFLOW.md) |
| syscall / native boundaries | [SYSCALL-BOUNDARIES](docs/SYSCALL-BOUNDARIES.md) |
| Known-defect ledger | [DEFECT-LEDGER](docs/DEFECT-LEDGER.md) |
| Release notes | [RELEASE-NOTES](docs/RELEASE-NOTES.md) |

## Contributing

- Read [`AGENTS.md`](AGENTS.md) first — repository conventions, including "an app change must be published to the build center" and "projection and protocol limits must stay aligned".
- **Read the [defect ledger](docs/DEFECT-LEDGER.md) before touching judgement logic**: fixing one instance of a class of bug does not fix the class.
- Capture or JSON-contract changes need unit tests plus `.\gradlew.bat :app:assembleDebug :app:testDebugUnitTest`; a successful build is not a device result.
- Report verified and unverified work separately; pushing to Git is left to a human.
- Update the user-facing notice and privacy docs before adding any sensitive identifier or outbound transfer.
- Taking over or handing off this repository: start from the [handoff page](docs/HANDOFF.md), then pick work from the [roadmap](docs/ROADMAP.md).

## License

[Apache License 2.0](LICENSE).

---

<div align="center">
<sub>Artwork lives in <a href="assets/">assets/</a> — all WebP, about 120 KiB in total so the page stays fast.</sub><br>
<sub>Chinese (default): <a href="README.md">README.md</a></sub>
</div>
