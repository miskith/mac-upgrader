BINARY := mac-upgrader
MODULE := github.com/miskith/mac-upgrader
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo "none")
DATE    ?= $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")
LDFLAGS := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.date=$(DATE)

.PHONY: build run test test-race vet fmt clean install

build:
	go build -ldflags "$(LDFLAGS)" -o bin/$(BINARY) ./cmd/mac-upgrader

run: build
	./bin/$(BINARY)

test:
	go test ./...

test-race:
	go test -race -count=1 ./...

vet:
	go vet ./...

fmt:
	gofmt -s -w .

install:
	go install -ldflags "$(LDFLAGS)" ./cmd/mac-upgrader

clean:
	rm -rf bin dist coverage.txt coverage.html
