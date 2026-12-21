# mokou-meme build targets.
#   make build          build ./mokou-meme for this machine
#   make test           vet + tests with the race detector
#   make dist           cross-compile release binaries into dist/
#   make docker         build the Docker image locally (IMAGE=..., VERSION=...)
#   make docker-push    build for amd64 + arm64 and push to Docker Hub
VERSION ?= 0.3.0
IMAGE   ?= zeppelinsforever/mokou-meme
LDFLAGS := -s -w -X main.version=$(VERSION)
PKG     := ./cmd/mokou-meme

.PHONY: build test dist docker docker-push
build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o mokou-meme $(PKG)
test:
	go vet ./... && go test -race ./...
dist:
	@mkdir -p dist
	GOOS=linux   GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/mokou-meme-linux-amd64 $(PKG)
	GOOS=linux   GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/mokou-meme-linux-arm64 $(PKG)
	GOOS=darwin  GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/mokou-meme-macos-arm64 $(PKG)
	GOOS=darwin  GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/mokou-meme-macos-amd64 $(PKG)
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/mokou-meme-windows-amd64.exe $(PKG)
docker:
	docker build --build-arg VERSION=$(VERSION) -t $(IMAGE):$(VERSION) -t $(IMAGE):latest .
docker-push:
	docker buildx build --platform linux/amd64,linux/arm64 --build-arg VERSION=$(VERSION) \
		-t $(IMAGE):$(VERSION) -t $(IMAGE):latest --push .
