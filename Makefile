BINARY := node-gdrive
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build test test-coverage test-integration vet lint clean

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o $(BINARY) ./cmd/node-gdrive

test:
	go test -race ./...

test-coverage:
	go test -race -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -n 1

test-integration:
	go test -tags=integration -v ./internal/drive

vet:
	go vet ./...

lint:
	golangci-lint run

clean:
	rm -f $(BINARY) $(BINARY).exe coverage.out
	rm -rf dist
