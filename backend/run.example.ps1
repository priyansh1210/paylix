# Copy to run.ps1 (git-ignored) and fill in your own values.
$env:DATABASE_URL               = "postgres://paylix:<password>@localhost:5432/paylix?sslmode=disable"
$env:REDIS_URL                  = "redis://:<password>@localhost:6379/0"
$env:JWT_SECRET                 = "<64-char random hex>"
$env:BACKEND_SIGNER_PRIVATE_KEY = "<64-char hex ECDSA key>"

# Blockchain — Polygon Amoy testnet
$env:DEPLOYER_PRIVATE_KEY       = "<relayer wallet private key>"
$env:POLYGON_AMOY_RPC           = "https://rpc-amoy.polygon.technology"
$env:VOUCHER_REDEEMER_ADDRESS   = "<deployed VoucherRedeemer address>"
$env:PAYMENT_VAULT_ADDRESS      = "<deployed PaymentVault address>"
$env:LISTENER_START_BLOCK       = "<block to start listening from>"

go run ./cmd/server
