.PHONY: help install contracts-compile contracts-test contracts-node contracts-deploy \
        db-up db-down backend-run backend-build all-up

SHELL := bash

help:
	@echo ""
	@echo "  Paylix — local dev commands"
	@echo ""
	@echo "  make install            Install contract npm deps"
	@echo "  make contracts-compile  Compile Solidity contracts"
	@echo "  make contracts-test     Run Hardhat test suite"
	@echo "  make contracts-node     Start local Hardhat node (port 8545)"
	@echo "  make contracts-deploy   Deploy to local Hardhat node"
	@echo ""
	@echo "  make db-up              Start Postgres + Redis via Docker"
	@echo "  make db-down            Stop Docker containers"
	@echo ""
	@echo "  make backend-run        Run Go backend (requires Go 1.22+)"
	@echo "  make backend-build      Build Go backend binary"
	@echo ""
	@echo "  make all-up             db-up + backend-run (requires Go)"
	@echo ""

install:
	cd contracts && npm install

contracts-compile:
	cd contracts && npx hardhat compile

contracts-test:
	cd contracts && npx hardhat test

contracts-node:
	cd contracts && npx hardhat node

contracts-deploy:
	cd contracts && npx hardhat run scripts/deploy.js --network localhost

db-up:
	cd infrastructure && docker compose up postgres redis -d

db-down:
	cd infrastructure && docker compose down

backend-run:
	cd backend && go run ./cmd/server

backend-build:
	cd backend && go build -o ../bin/paylix-server ./cmd/server

backend-tidy:
	cd backend && go mod tidy

all-up: db-up
	cd backend && go run ./cmd/server
