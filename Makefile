VERSION ?= 0.2.0
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build test dist
build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o mokou ./cmd/mokou
test:
	go vet ./... && go test -race ./...
dist:
	@mkdir -p dist
	GOOS=linux   GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/mokou-linux-amd64 ./cmd/mokou
	GOOS=linux   GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/mokou-linux-arm64 ./cmd/mokou
	GOOS=darwin  GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/mokou-macos-arm64 ./cmd/mokou
	GOOS=darwin  GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/mokou-macos-amd64 ./cmd/mokou
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/mokou-windows-amd64.exe ./cmd/mokou
