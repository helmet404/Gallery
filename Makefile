# Gallery - common tasks.  `make help` lists them.
export GOTOOLCHAIN ?= local
BIN      := bin/gallery
DATA     ?= ./data
PYTHON   ?= python3

.PHONY: help build run dev fmt vet test ai-test e2e nginx-e2e check package clean

help:
	@echo "build      compile bin/gallery (frontend embedded)"
	@echo "run        build + run on 127.0.0.1:4829 with data in $(DATA)"
	@echo "dev        run serving web/static from disk (edit JS/CSS, just reload)"
	@echo "test       Go unit tests"
	@echo "ai-test    FastAPI service tests (dummy backend, no model download)"
	@echo "e2e        throw-away server + upload/API checks + headless-browser UI checks (scripts/e2e.sh)"
	@echo "nginx-e2e  live nginx X-Accel-Redirect test (needs root + nginx; run: sudo make nginx-e2e)"
	@echo "check      fmt + vet + test + ai-test"
	@echo "package    build ../gallery-project.zip"

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BIN) ./cmd/gallery

run: build
	GALLERY_DATA=$(DATA) $(BIN)

dev:
	GALLERY_DATA=$(DATA) GALLERY_WEB_DIR=$(CURDIR)/web/static go run ./cmd/gallery

fmt:
	gofmt -w cmd internal web

vet:
	go vet ./...

test:
	go test ./...

ai-test:
	cd ai && AI_BACKEND=dummy $(PYTHON) -m pytest -q tests

e2e:
	scripts/e2e.sh

nginx-e2e:
	scripts/nginx_e2e.sh

check: fmt vet test ai-test

package:
	cd .. && rm -f gallery-project.zip && zip -qr gallery-project.zip $(notdir $(CURDIR)) \
	  -x '*/data/*' '*/bin/*' '*/__pycache__/*' '*/.pytest_cache/*' '*/ai/venv/*' '*/ai/models/*' '*.db' '*.db-wal' '*.db-shm'

clean:
	rm -rf bin
