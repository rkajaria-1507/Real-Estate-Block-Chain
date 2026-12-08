# Common tasks. CI runs the same commands.
TEST_DATABASE_URL ?= postgres://registry:registry-dev-only@localhost:5432/registry?sslmode=disable

.PHONY: up down test test-unit lint chaincode-test build

up:            ## run the prototype with docker compose
	docker compose -f deploy/compose/docker-compose.yml up --build

down:
	docker compose -f deploy/compose/docker-compose.yml down

build:
	go build ./...

test-unit:     ## tests that need no database
	go test ./...

test:          ## everything, against a Postgres you can CREATE DATABASE on
	TEST_DATABASE_URL=$(TEST_DATABASE_URL) go test -race -count=1 ./...

chaincode-test:
	cd chaincode/recordanchor && go test ./...

lint:
	test -z "$$(gofmt -l ./cmd ./internal ./db ./chaincode)" || (gofmt -l ./cmd ./internal ./db ./chaincode; exit 1)
	go vet ./...
	cd chaincode/recordanchor && go vet ./...
