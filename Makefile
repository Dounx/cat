GOOS := $(shell go env GOOS)
EXE := $(if $(filter windows,$(GOOS)),.exe,)
GO_PLUGINS := telegram feishu dingtalk email github onebot qqbot wecom rss rsshub webwatch apiwatch schedule claude-desktop chatgpt-desktop antigravity deepseek-harness llm magpie jev
NODE_PLUGINS := discord

VERSION_FLAG := $(if $(CAT_VERSION),-X github.com/dounx/cat/app.Version=$(CAT_VERSION))

.PHONY: all frontend plugins catd desktop app test fmt fmt-check run run-web dev dev-web clean

all: frontend plugins catd

frontend:
	cd frontend && pnpm install && pnpm build

plugins:
	@for p in $(GO_PLUGINS); do \
		if [ -d plugins/$$p ]; then echo "build plugin $$p"; go build -o plugins/$$p/cat-plugin-$$p$(EXE) ./plugins/$$p || exit 1; fi; \
	done
	@for p in $(NODE_PLUGINS); do \
		if [ -d plugins/$$p ]; then echo "build plugin $$p"; (cd plugins/$$p && bun install --silent && bun run build) || exit 1; fi; \
	done

catd:
	go build $(if $(VERSION_FLAG),-ldflags "$(VERSION_FLAG)") -o bin/catd$(EXE) ./cmd/catd

desktop: frontend
	$(if $(filter windows,$(GOOS)),sh desktop/windows/syso.sh)
	cd desktop && go build -tags production -ldflags "-s -w $(VERSION_FLAG)$(if $(filter windows,$(GOOS)), -H windowsgui)" -o ../bin/cat-desktop$(EXE) .

app: desktop plugins
	sh desktop/package-$(patsubst darwin,macos,$(GOOS)).sh

test:
	go test ./...
	cd sdk/go && go test ./...
	cd desktop && go vet ./... && go test ./...
	cd frontend && pnpm test
	cd sdk/node && npx tsc -p .
	cd plugins/discord && npx tsc -p .

PRETTIER_PATHS := src vite.config.ts ../sdk/node/src ../plugins/discord/src

fmt:
	gofmt -w $$(git ls-files '*.go')
	cd frontend && pnpm exec prettier --write $(PRETTIER_PATHS)

fmt-check:
	@out=$$(gofmt -l $$(git ls-files '*.go')); \
	if [ -n "$$out" ]; then echo "Not gofmt-formatted (run 'make fmt'):"; echo "$$out"; exit 1; fi
	cd frontend && pnpm exec prettier --check $(PRETTIER_PATHS)

run: desktop plugins
	./bin/cat-desktop$(EXE) --plugins ./plugins $(ARGS)

run-web: all
	./bin/catd$(EXE) --plugins ./plugins $(ARGS)

dev:
	@mkdir -p frontend/dist
	@EXE=$(EXE) MAKE=$(MAKE) sh scripts/dev.sh $(ARGS)

dev-web:
	@mkdir -p frontend/dist
	@EXE=$(EXE) MAKE=$(MAKE) DEV_TARGET=web sh scripts/dev.sh $(ARGS)

clean:
	rm -rf bin frontend/dist/assets
	rm -f plugins/*/cat-plugin-* desktop/*.syso
