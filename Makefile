# The UI is built into web/dist (committed, so `go build` alone works) and embedded in the binary.
#
#   make build   install web/ dependencies, build the UI into web/dist, build ./local-review
#   make dev     the Go server (on DEV_REPO, port DEV_PORT) plus Vite with hot reload on :5173,
#                which proxies the API to the Go server; open http://127.0.0.1:5173/
#   make test    Go, web unit tests and type checks
#   make e2e     the Playwright end-to-end tests (needs `npx --prefix web playwright install chromium`)

DEV_REPO ?= $(CURDIR)
DEV_PORT ?= 7400

.PHONY: build web dev test e2e

build: web
	go build -o local-review ./cmd/local-review

web: web/node_modules/.installed
	npm --prefix web run build

web/node_modules/.installed: web/package.json web/package-lock.json
	npm --prefix web ci
	touch $@

dev: web/node_modules/.installed
	go build -o local-review ./cmd/local-review
	@trap 'kill $$(jobs -p) 2>/dev/null; exit 0' EXIT INT TERM; \
	(cd "$(DEV_REPO)" && LOCAL_REVIEW_UI_ORIGIN=http://127.0.0.1:5173 exec "$(CURDIR)/local-review" serve --no-open --port $(DEV_PORT)) & \
	LOCAL_REVIEW_BACKEND=http://127.0.0.1:$(DEV_PORT) npm --prefix web run dev -- --host 127.0.0.1 & \
	wait

test: web/node_modules/.installed
	go vet ./...
	go test ./...
	npm --prefix web run check
	npm --prefix web test

e2e: web
	npm --prefix web run e2e
