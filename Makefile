VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
REVISION ?= $(shell git rev-parse HEAD 2>/dev/null)
LDFLAGS := -s -w -X main.version=$(VERSION) -X main.revision=$(REVISION)
DEV_ENV := VITRINE_DATABASE_URL=sqlite://$(CURDIR)/data/vitrine.db \
	VITRINE_ADMIN_EMAIL=admin@localhost VITRINE_ADMIN_PASSWORD=admin-password

.PHONY: web build run dev test e2e lint docker clean

web: ## Build the SPA into web/dist
	cd web && npm ci --no-audit --no-fund && npm run build

build: web ## Build bin/vitrine (SPA embedded)
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o bin/vitrine ./cmd/vitrine

run: build ## Run the binary on :8080 (admin@localhost / admin-password)
	@mkdir -p data
	$(DEV_ENV) ./bin/vitrine serve

dev: ## API on :8080 + Vite on :5173 with hot reload; open http://localhost:5173
	@mkdir -p data
	@test -d web/node_modules || (cd web && npm ci --no-audit --no-fund)
	@trap 'kill 0' INT TERM; \
	$(DEV_ENV) VITRINE_PUBLIC_URL=http://localhost:5173 go run ./cmd/vitrine serve & \
	(cd web && npm run dev) & \
	wait

test: ## Go tests + SPA typecheck
	go test ./...
	cd web && npm run typecheck

e2e: ## Browser end-to-end suite against a throwaway server (docs/testing.md)
	cd e2e && npm ci --no-audit --no-fund && npx playwright install chromium && npx playwright test

lint: ## Same checks as CI: gofmt, vet, golangci-lint
	test -z "$$(gofmt -l cmd internal skills web/embed.go)"
	go vet ./...
	golangci-lint run ./...

docker: ## Build the container image
	docker build --build-arg VERSION=$(VERSION) -t vitrine:$(VERSION) .

clean:
	rm -rf bin web/node_modules
	find web/dist -mindepth 1 ! -name .gitkeep -delete 2>/dev/null || true
