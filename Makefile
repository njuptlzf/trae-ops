BIN := bin/trops
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

.PHONY: build test race cover vet fmt bench dist clean-dist clean

PLATFORMS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64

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

# 交叉编译发布物并生成校验和
dist:
	rm -rf dist && mkdir -p dist
	@for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; ext=""; \
		[ "$$os" = "windows" ] && ext=".exe"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath \
			-ldflags "-s -w -X main.Version=$(VERSION)" \
			-o dist/trops-$$os-$$arch$$ext ./cmd/trops || exit 1; \
	done
	@cd dist && (command -v sha256sum >/dev/null && sha256sum * > checksums.txt || shasum -a 256 * > checksums.txt)

clean-dist:
	rm -rf dist

clean:
	rm -rf bin
