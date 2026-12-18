.PHONY: fmt vet lint test cover-branch dogfood check

GO ?= go
GO_TEST_FLAGS ?=
STATICCHECK ?= $(shell command -v staticcheck 2>/dev/null || echo "$$($(GO) env GOPATH)/bin/staticcheck")
GOPLS ?= $(shell command -v gopls 2>/dev/null || echo "$$($(GO) env GOPATH)/bin/gopls")
PARE_GO_COVER ?= $(shell command -v pare-go-cover 2>/dev/null || echo "$$($(GO) env GOPATH)/bin/pare-go-cover")
COVER_OUT ?= ./pare-go-coverage.json

fmt:
	@unformatted=$$(gofmt -l .); \
	if [ -n "$$unformatted" ]; then \
		echo "Unformatted Go files:"; \
		echo "$$unformatted"; \
		exit 1; \
	fi

vet:
	$(GO) vet ./...

lint:
	$(STATICCHECK) ./...
	@if [ -x "$(GOPLS)" ]; then \
		out=$$($(GOPLS) check $$(find . -name '*.go' -not -path './.git/*')); \
		if [ -n "$$out" ]; then \
			echo "$$out"; \
			exit 1; \
		fi; \
	fi

test:
	@out=$$($(GO) test $(GO_TEST_FLAGS) -v -cover ./...); \
	status=$$?; \
	echo "$$out"; \
	if [ $$status -ne 0 ]; then exit $$status; fi; \
	bad=$$(echo "$$out" | grep -E 'coverage: [0-9]+\.[0-9]+% of statements' | grep -v 'coverage: 100\.0% of statements' || true); \
	if [ -n "$$bad" ]; then \
		echo "Coverage below 100.0%:"; \
		echo "$$bad"; \
		exit 1; \
	fi

cover-branch:
	$(PARE_GO_COVER) -o $(COVER_OUT) ./...
	$(GO) run ./cmd/pare-go check --coverage-only --coverage $(COVER_OUT) --line-floor 100 --branch-floor 100 --show-missing --format text

dogfood:
	$(GO) run ./cmd/pare-go check --fail-on-warn --format text

check: fmt vet lint test cover-branch dogfood
