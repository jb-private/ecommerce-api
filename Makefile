.PHONY: fmt lint test build

fmt:
	go fmt ./...

lint:
	go tool golangci-lint run ./...

test:
	go test -race ./...

build:
	go build ./cmd/api ./cmd/worker
