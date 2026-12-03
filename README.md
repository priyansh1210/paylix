# Paylix — Industry-Grade Secure Offline Blockchain Payment System

## Architecture Overview

```
Paylix/
├── contracts/          # Solidity smart contracts (Hardhat · Polygon)
│   ├── LCUToken.sol          — ERC-20 Local Currency Unit token
│   ├── PaymentVault.sol      — On-chain balance management
│   └── VoucherRedeemer.sol   — Offline voucher verification & settlement
│
├── backend/            # Go + Gin REST API
│   ├── cmd/server/           — Entry point
│   └── internal/
│       ├── auth/             — JWT auth, registration, login, logout
│       ├── voucher/          — ECDSA voucher issuance, credit, settlement
│       ├── wallet/           — Balance queries, history, quota sync
│       ├── fraud/            — Rate limiting, anomaly detection, device flagging
│       └── db/               — PostgreSQL + Redis setup + migrations
│
├── mobile/
│   ├── ios/            # Swift (Secure Enclave · AVFoundation QR)
│   └── android/        # Kotlin (Android Keystore · CameraX · ML Kit QR)
│
└── infrastructure/     # Docker Compose (Postgres + Redis + Backend)
```

## Quick Start

### 1. Environment
```bash
cp .env.example .env
# Fill in all secrets
```

### 2. Start local infrastructure
```bash
cd infrastructure
docker compose up -d
```

### 3. Smart contracts (local Hardhat node)
```bash
cd contracts
npm install
npx hardhat node
npx hardhat run scripts/deploy.js --network localhost
```

### 4. Run tests
```bash
npx hardhat test
```

## Offline Payment Flow

```
Sender (offline)
  │  1. Request voucher from backend (online, max 5 per sync)
  │  2. Backend signs voucher with ECDSA key
  │  3. QR displayed to receiver
  ▼
Receiver (offline)
  │  4. Scans QR → validates expiry
  │  5. Goes online → submits to backend
  │  6. Backend verifies signature + nonce order
  │  7. Pending balance credited
  ▼
Blockchain (Polygon)
  │  8. VoucherRedeemer.redeemVoucher() called
  │  9. On-chain: signature, nonce, replay, expiry verified
  │  10. PaymentVault.settlePending() → funds moved to main
  ▼
Both parties fully settled
```

## Security Model

| Threat | Mitigation |
|---|---|
| Private key theft | Secure Enclave (iOS) / StrongBox Keystore (Android) — non-exportable |
| Replay attack | Unique voucherId tracked on-chain, Redis bloom filter |
| Double-spend | Nonce ordering enforced both off-chain and on-chain |
| Expired voucher | 24h TTL, checked both backend and smart contract |
| Compromised device | Attestation check; offline mode disabled if failed |
| Quota abuse | Max 5 offline txns per sync; rate-limited on backend |
| Balance manipulation | Pending wallet isolation; only settled after blockchain confirmation |
| Fraud | Real-time anomaly detection, audit log, device flagging |

## Tech Stack

| Layer | Technology |
|---|---|
| Blockchain | Polygon (MATIC) — Solidity 0.8.24 |
| Smart contracts | OpenZeppelin v5, Hardhat |
| Backend | Go 1.22, Gin, pgx v5, go-redis v9 |
| Database | PostgreSQL 16 + Redis 7 |
| iOS | Swift, SwiftUI, Secure Enclave, AVFoundation |
| Android | Kotlin, Jetpack Compose, Android Keystore, CameraX, ML Kit |
| Auth | ECDSA (secp256k1) + JWT (HS256) |
| Currency | LCU (Local Currency Units) — 10,000 simulated bank grant |
