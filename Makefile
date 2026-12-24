APP=notes-core
DB?=./data/notes.db

.PHONY: dev build test test-backend test-frontend bench tidy

dev:
	./run.sh

tidy:
	cd backend && go mod tidy
	cd frontend && npm install

build:
	cd frontend && npm install && npm run build
	mkdir -p dist
	cd backend && go build -o ../dist/$(APP) ./cmd/server

test-backend:
	cd backend && go test ./...

test-frontend:
	cd frontend && npm test

test: test-backend test-frontend

bench:
	cd backend && go test -run '^$$' -bench '^BenchmarkSQLiteReadPaths$$' -benchmem -benchtime=2s ./internal/database
