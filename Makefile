.PHONY: all build run test test-v clean tidy lint check-deps

APP_NAME = clip-merger
GO ?= /usr/local/go/bin/go
FFMPEG ?= ffmpeg
FFPROBE ?= ffprobe

all: test build

check-deps:
	@command -v $(GO) >/dev/null 2>&1 || { echo "Error: go not found at $(GO)"; exit 1; }
	@command -v $(FFMPEG) >/dev/null 2>&1 || { echo "Error: $(FFMPEG) not found in PATH"; exit 1; }
	@command -v $(FFPROBE) >/dev/null 2>&1 || { echo "Error: $(FFPROBE) not found in PATH"; exit 1; }
	@$(GO) version
	@$(FFMPEG) -version | head -n 1
	@$(FFPROBE) -version | head -n 1

build:
	@mkdir -p bin
	$(GO) build -o bin/$(APP_NAME) ./cmd/clip-merger

run:
	$(GO) run ./cmd/clip-merger

test:
	$(GO) test ./...

test-v:
	$(GO) test -v -race ./...

tidy:
	$(GO) mod tidy

clean:
	@rm -rf bin/ tmp/ data/

