# aspectraOS – all tools run in Docker containers; nothing is installed on the host.
ROOT := $(shell pwd)
VERSION ?= 0.12.2
# GitHub repository aspectraOS updates itself from (preset in every build)
UPDATE_REPO ?= aspectra-world/01_aspectraOS
# public half of the release signing key (private half: .secrets/update.key or CI secret)
UPDATE_PUBKEY = $(shell cat keys/update.pub 2>/dev/null)
LDFLAGS = -s -w -X main.Version=$(VERSION) -X aspectra.local/aspectrad/internal/selfupdate.PublicKey=$(UPDATE_PUBKEY) -X aspectra.local/aspectrad/internal/selfupdate.DefaultRepo=$(UPDATE_REPO)
export ASPECTRA_ROOT := $(ROOT)

NODE  = docker run --rm -v "$(ROOT)/frontend:/app" -v aspectra-node-modules:/app/node_modules -w /app node:22-alpine
GO    = docker run --rm -v "$(ROOT)/backend:/src" -v aspectra-gocache:/go -w /src golang:1-trixie


.PHONY: volumes frontend preview backend release signing-key agent test dev dev-down iso iso-test clean clean-all

volumes:
	@docker volume create aspectra-gocache >/dev/null
	@docker volume create aspectra-node-modules >/dev/null

frontend: volumes
	$(NODE) sh -c 'npm ci --no-audit --no-fund && npx tsc -b && npx vite build'
	rm -rf backend/internal/web/dist && mkdir -p backend/internal/web/dist && cp -R frontend/dist/. backend/internal/web/dist/ && touch backend/internal/web/dist/.keep

# Design preview: one self-contained HTML file with sample data (no backend, no ISO).
preview: volumes
	docker run --rm -v "$(ROOT):/repo" -v aspectra-node-modules:/repo/frontend/node_modules -w /repo/frontend node:22-alpine \
	  sh -c 'npm ci --no-audit --no-fund >/dev/null && npx tsc -b && npx vite build --mode demo --logLevel warn && mkdir -p ../preview && node scripts/inline-preview.mjs ../preview/aspectraOS-preview.html'

# Linux amd64 binary for the ISO (static, no cgo)
backend: frontend
	@test -n "$(UPDATE_PUBKEY)" || echo "WARN: keys/update.pub missing – this build cannot install aspectraOS updates (make signing-key)"
	$(GO) sh -c 'CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o /src/bin/aspectrad-amd64 ./cmd/aspectrad'

# One-time: create the Ed25519 release key. Private key stays in .secrets/ (gitignored).
signing-key: volumes
	docker run --rm -v "$(ROOT):/repo" -v aspectra-gocache:/go -w /repo/backend golang:1-trixie go run ./cmd/aspectra-release keygen /repo/.secrets/update.key /repo/keys/update.pub

# Signed update package for GitHub releases: release/aspectraos-update-amd64.tar.gz(.sig)
# Key: .secrets/update.key, or $$ASPECTRA_SIGNING_KEY (CI).
release: backend
	mkdir -p release
	docker run --rm -v "$(ROOT):/repo" -v aspectra-gocache:/go -e ASPECTRA_SIGNING_KEY -w /repo/backend golang:1-trixie sh -c '\
	  go run ./cmd/aspectra-release pack --version $(VERSION) --bin bin/aspectrad-amd64 --catalog ../catalog --out ../release/aspectraos-update-amd64.tar.gz && \
	  if [ -n "$$ASPECTRA_SIGNING_KEY" ]; then K=-; else K=../.secrets/update.key; fi && \
	  go run ./cmd/aspectra-release sign $$K ../release/aspectraos-update-amd64.tar.gz && \
	  go run ./cmd/aspectra-release verify ../keys/update.pub ../release/aspectraos-update-amd64.tar.gz'

# Remote Docker agent image (run on other Docker hosts, see docs/AGENT.md)
agent:
	docker build -f agent/Dockerfile --build-arg VERSION=$(VERSION) -t aspectra-agent:$(VERSION) backend

test: volumes
	docker run --rm -v "$(ROOT)/backend:/src" -v "$(ROOT)/catalog:/catalog:ro" -e ASPECTRA_CATALOG=/catalog -v aspectra-gocache:/go -w /src golang:1-trixie sh -c 'go vet ./... && go test ./...'
	$(NODE) sh -c 'npm ci --no-audit --no-fund >/dev/null && npx tsc -b'

dev: volumes
	mkdir -p .dev-data
	docker compose -f dev/compose.yml up -d --build

dev-down:
	docker compose -f dev/compose.yml down

iso: backend
	./os/build-iso.sh $(VERSION)

iso-test:
	ASPECTRA_ISO_VERSION=$(VERSION) ./tests/qemu/run.sh

# Removes build intermediates + caches (keeps release/ and dev data)
clean:
	rm -rf frontend/dist frontend/dist-preview preview backend/bin os/build
	-docker image rm aspectra-iso-builder aspectra-rootfs aspectra-dev-backend 2>/dev/null
	-docker volume rm aspectra-iso-cache 2>/dev/null

# Also removes dependency caches and dev data
clean-all: clean
	-docker compose -f dev/compose.yml down
	-docker volume rm aspectra-gocache aspectra-node-modules 2>/dev/null
	rm -rf .dev-data
