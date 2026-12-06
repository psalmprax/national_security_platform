# National Security Platform (Nigeria)

A sovereign, national-scale security architecture designed to bridge community leadership with national intelligence. This platform empowers trusted Traditional Rulers with secure reporting tools and provides intelligence agencies with AI-augmented situational awareness.

## 🏗 System Architecture

The system follows a resilient, distributed, and event-driven architecture:

- **Secured Ingestion (Go)**: High-throughput API handling encryption, RBAC, and auditing.
- **Intelligence Service (Python)**: gRPC-based AI service for threat classification and severity scoring.
- **Spatial Triage Engine (PostGIS)**: Automated LGA/State resolution and monarch-specific location protocols.
- **Offline-First Mobile (Flutter)**: Icon-centric Panic UI with local SQLite persistence and PKI signing.
- **Command Dashboard (Next.js)**: Real-time geospatial triage center for intelligence analysts.
- **Infrastructure**: NATS JetStream (Message Bus), CockroachDB (Distributed SQL), Redis (Cache).

Detailed design specs: [Architecture Design Document](docs/architecture_design.md)

---

## 🔐 Security & Accountability Stack

This platform meeting national security standards through multiple defensive layers:

- **Identity**: PKI-bound onboarding binds users to specific hardware (HWID).
- **Encryption**: 
    - **At Rest**: Application-layer AES-GCM (256-bit) for sensitive alert content.
    - **Transit**: Enforced TLS 1.3 (HTTPS) and Service-to-Service mTLS (gRPC).
- **Access Control (ABAC)**: Granular 5-level clearance hierarchy (Top Secret -> Unclassified) with automatic data redaction.
- **Role-Based Access (RBAC)**: JWT-based Role enforcement via Go middleware.
- **Integrity**: Signed, sequence-bound Ed25519 evidence records are being introduced; historical unsigned records remain explicitly unverified.
- **Observability**: Structured JSON access logging for all Dashboard requests (audit trail).
- **Resilience**: Offline-first mobile persistence for "Network Dark Zones."

**Centralized Access & Identity Management**:
A dedicated dashboard for authorised Security Officers to manage the platform's security posture. Located at the main portal, this interface allows for:
- **Personnel Clearance Management**: Real-time updates to user clearance levels.
- **Intelligence Classification**: Control over the classification of alerts and intelligence assets.
- **Role-Based Access Control (RBAC)**: Creation and management of user roles and their associated permissions.
- **Audit Trail**: A comprehensive log of all security-related actions taken within the platform.
- **Success/Error Notifications**: The dashboard now provides clear, immediate feedback for all administrative actions, ensuring that the outcome of any operation is explicitly clear to the administrator.

---

## 🚀 Getting Started (Docker Orchestration)

The entire platform is containerized and managed via Docker Compose.

### 1. Prerequisites
- Docker & Docker Compose
- *Optional*: Node.js (v18+) if you wish to run the Web Dashboard outside of Docker.

### 2. Launch the Platform
```bash
scripts/generate_certs.sh     # once per machine: certificates for HTTPS and the database
scripts/dev_env.sh            # once per machine: .env with new random development secrets
docker-compose up --build
```
Certificates, keys and secrets are made on each machine and never committed;
Compose refuses to start without them. Copies made before December 2026
contain published keys and credentials: see
[docs/credentials.md](docs/credentials.md).
*Note: This will build all platform services and pull them behind a Unified Security Gateway (Nginx).*

### 2a. Configure Mapbox (Optional but Recommended)
The 3D Situation Map requires a valid Mapbox Public Access Token.
1.  **Sign Up**: Go to [mapbox.com](https://www.mapbox.com/) and create a free account.
2.  **Get Token**: After logging in, navigate to your [Account Dashboard](https://account.mapbox.com/).
3.  **Copy Default Token**: Under "Access tokens", copy your **Default public token** (starts with `pk.`).
4.  **Configure Platform**:
    - **Option A (Persistent)**: Open `docker-compose.yml`, find the `web-dashboard` service, and replace the placeholder in `NEXT_PUBLIC_MAPBOX_TOKEN`.
    - **Option B (Temporary)**: Run `export NEXT_PUBLIC_MAPBOX_TOKEN=pk.your_token_here` in your terminal before starting Docker.

### 3. Seed Local Development Data

The demo seeder is for a disposable local development database only. Never run
`seed_database.sh` against staging, a shared test environment or production.
It creates synthetic scenarios and must not be interpreted as verified
operational intelligence. The legacy sample accounts were quarantined by
migration 000049; do not rely on historical demo phone numbers or shared
default passwords. Create named test accounts with unique credentials in a
throwaway environment instead.

### 4. Unified Service Access
The platform is unified under a single entry point (Gateway) for consistency:
- **Main Portal (Dashboard)**: [https://localhost:8085](https://localhost:8085)
- **Agency Command Portal**: [https://localhost:8085/agency/portal](https://localhost:8085/agency/portal)
- **Mobile Client (Simulation)**: [https://localhost:8085/mobile/](https://localhost:8085/mobile/)
- **Security API (Alerts)**: [https://localhost:8085/api/v1/alerts](https://localhost:8085/api/v1/alerts)
- **Security Compliance (Admin)**: [https://localhost:8085/api/v1/system/security-scans](https://localhost:8085/api/v1/system/security-scans)
- **System Pulse (Health)**: [https://localhost:8085/api/v1/system/status](https://localhost:8085/api/v1/system/status)
- **CockroachDB UI**: [http://localhost:8081](http://localhost:8081)
- **MinIO Console**: [http://localhost:9001](http://localhost:9001)
- **Login Portal**: [https://localhost:8085/login](https://localhost:8085/login)

### 5. Test accounts

No shared demo login credentials are published in this repository. Create
unique development accounts through the local onboarding workflow and use
non-production datasets. Do not copy production personal data into local
development. Migration 000049 rejects known legacy demo users and clears
their password hashes; older branches or database volumes may still contain
accounts that require separate review.

> [!IMPORTANT]
> Role permissions and information clearance are separate controls. Configure
> only the permissions and clearance justified for each test account.

---

## 🛠 Operational Flow (Verification)

1. **Onboard**: Register a mock ruler via the Core API to receive your secure access token.
2. **Submit Alert**: Access the **Mobile Client**, bypass the biometric check, and trigger a "Panic" alert.
3. **Analyze**: The **Intelligence Service** automatically categories the threat and assigns a severity score.
4. **Triage**: Open the **Web Dashboard** to see the alert appear in real-time on the map and in the Triage Sidebar.
5. **Audit**: Verify the SHA-256 content hash in the `audit_logs` table.

---

## ⚠️ Troubleshooting (Web Errors)

If you see red lines/errors in the `web/` folder (e.g., `Module not found 'react'`):
These are **environmental linting errors** in your IDE because `node_modules` are not present locally. 

**To Fix**:
1. `cd web`
2. `npm install` (requires local Node.js)

### ⚠️ WebGL Support (Chrome/Linux)
If you see "WebGL is not supported" in Chrome, follow these steps to enable hardware acceleration:
1. **Enable Hardware Acceleration**: Go to `chrome://settings/system` and toggle **"Use hardware acceleration when available"** to **ON**.
2. **Override Rendering List**: Go to `chrome://flags`, search for **"Override software rendering list"**, and set it to **Enabled**.
3. **Verify Status**: Navigate to `chrome://gpu` and ensure "WebGL" says **Hardware accelerated**.

*Rest assured, the code is 100% valid and builds successfully inside the Docker container.*

---

## 📂 Key Documentation
- [Full Project Walkthrough](docs/walkthrough.md)
- [Architecture Design Document](docs/architecture_design.md)
- [Capability & Performance Roadmap](docs/roadmap.md) ⭐ **NEW: Phase 4 Features Implemented**
- [API Documentation](docs/api_documentation.md)
- [Scaling & Deployment Guide](docs/scaling_guide.md)
- [Mobile Testing Guide](docs/mobile_testing_guide.md)
- [Mobile App Store Publication Guide](docs/mobile_publication_guide.md)
- [Feature Expansion Blueprint](docs/expansion_blueprint.md) ⭐ **V2.0+ Roadmap**
- [Eight Intelligence Capabilities](docs/intelligence_capabilities.md)
- [Data Governance](docs/data_governance.md)
- [Backup and Disaster Recovery](docs/backup_implementation_plan.md)
- [Credentials and Rotation](docs/credentials.md)
- [Production Environment Template](docs/production_environment_template.env.example)
- [Production MinIO Provisioner](scripts/provision_minio.sh)
- [Production Remediation Gates](docs/PRODUCTION_SECURITY_REMEDIATION_GATES.md)
- [Implementation Plan](docs/implementation_plan.md)
- [Investor Proposal](docs/Investor_proposal.md)
- [Active Task Checklist](docs/task.md)
- [Web Troubleshooting Guide](web/TROUBLESHOOTING.md)
- [Database Schema](platform/schema/001_initial_schema.sql)

---

- 🔐 **Advanced ABAC**: 5-level clearance hierarchy with automatic data redaction.

### Phase 5: Persistence & Layout Refinement (Feb 2026)
- 🧪 **Database Recovery**: Emergency schema resolution for orphaned simulation data (`mock_data_points`).
- 📱 **Mobile UI Hardening**: Responsive hamburger navigation drawer for all tactical and strategic dashboards.
- 🏗 **UI Decoupling**: Global implementation of **React Portals** to solve complex stacking contexts on mobile devices.

**Current Implementation Progress: 100% Core Infrastructure | 70% Feature Vertical APIs | 20% Frontend Modules**

---
See [roadmap.md](docs/roadmap.md) for implementation timeline and [expansion_blueprint.md](docs/expansion_blueprint.md) for V2.0+ planning.
