APP=notes-core
DB?=./data/notes.db

.PHONY: dev build test tidy

dev:
	./run.sh

tidy:
	cd backend && go mod tidy
	cd frontend && npm install

build:
	cd frontend && npm install && npm run build
	mkdir -p dist
	cd backend && go build -o ../dist/$(APP) ./cmd/server

test:
	cd backend && go test ./...
