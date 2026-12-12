GO ?= $(shell command -v go || echo /usr/local/go/bin/go)

.PHONY: all corpus build build-server build-web test test-go test-web bench-go bench run clean

all: corpus build

corpus:
	cd server && $(GO) run ./cmd/gen-corpus -out ../corpus -pages 500

build: build-web build-server

build-web:
	cd web && npm run build

build-server:
	mkdir -p bin
	cd server && $(GO) build -o ../bin/verdictstream ./cmd/verdictstream

test: test-go test-web

test-go:
	cd server && $(GO) test -race -v ./...

bench-go:
	cd server && $(GO) test -bench=. -benchmem ./internal/search/...

test-web:
	cd web && npm run typecheck && npm test

bench: corpus build
	python3 bench/run_bench.py

run: corpus build
	./bin/verdictstream -addr 127.0.0.1:8090 -corpus ./corpus -static ./web/dist

clean:
	rm -rf bin web/dist corpus/case_500p.pdf corpus/clauses.json corpus/manifest.json
