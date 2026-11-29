BIN := bin/trops
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

.PHONY: build test race cover vet fmt bench clean

build:
	go build -trimpath -ldflags "-s -w -X main.Version=$(VERSION)" -o $(BIN) ./cmd/trops

test:
	go test ./...

race:
	go test -race ./...

cover:
	go test ./... -coverprofile=coverage.out
	@go tool cover -func=coverage.out | tail -1
	@rm -f coverage.out

vet:
	go vet ./...

fmt:
	gofmt -w $$(find . -name '*.go' -not -path './bin/*')

bench: build
	$(BIN) bench

clean:
	rm -rf bin
