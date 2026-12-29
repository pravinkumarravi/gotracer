.PHONY: up down logs dev migrate seed reverb test test-unit test-feature test-integration test-fuzz soak-test test-fe test-e2e lint fmt typecheck build ci

up:
	docker compose up -d

down:
	docker compose down

logs:
	docker compose logs -f

dev:
	npm run dev

migrate:
	go run . migrate

seed:
	go run . db:seed

seed-fleet:
	go run . db:seed fleet

reverb:
	go run . reverb:start

test-unit:
	go test -race -count=1 ./internal/...

test-feature:
	go test -race -count=1 ./tests/feature/...

test-integration:
	docker compose --profile test up -d postgres_test redis
	TEST_DB_DSN="postgres://traccar:secret@127.0.0.1:5433/traccar_go_test?sslmode=disable&timezone=UTC" \
	TEST_REDIS_ADDR="127.0.0.1:6379" \
	go test -tags=integration -race -count=1 ./tests/integration/...

test-fuzz:
	go test -fuzz=FuzzOsmAndDecodeHTTP -fuzztime=10s ./internal/tracking/protocol/osmand/...
	go test -fuzz=FuzzGT06FrameDecoder -fuzztime=10s ./internal/tracking/protocol/gt06/...
	go test -fuzz=FuzzGT06Decode -fuzztime=10s ./internal/tracking/protocol/gt06/...
	go test -fuzz=FuzzTeltonikaFrameDecoder -fuzztime=10s ./internal/tracking/protocol/teltonika/...
	go test -fuzz=FuzzTeltonikaDecode -fuzztime=10s ./internal/tracking/protocol/teltonika/...
	go test -fuzz=FuzzH02FrameDecoder -fuzztime=10s ./internal/tracking/protocol/h02/...
	go test -fuzz=FuzzH02Decode -fuzztime=10s ./internal/tracking/protocol/h02/...

soak-test:
	go run ./cmd/simulator --protocol=osmand --devices=5 --count=20 --interval=100ms
	go run ./cmd/simulator --protocol=gt06 --devices=5 --count=20 --interval=100ms
	go run ./cmd/simulator --protocol=teltonika --codec=8e --devices=5 --count=20 --interval=100ms
	go run ./cmd/simulator --protocol=h02 --devices=5 --count=20 --interval=100ms

test-fe:
	npm run test

test-e2e:
	npm run test:e2e

test: test-unit test-fe

typecheck:
	npm run types:check

lint:
	golangci-lint run ./...

fmt:
	gofmt -w .

build:
	npm run build
	go build -o bin/traccar-go .

ci: fmt lint typecheck test-unit test-fe build
