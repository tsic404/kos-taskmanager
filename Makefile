# Local entry points for the run view. CI runs `lint`, `coverage`,
# `integration` and `package`, one step per target.
#
# The browser shell is plain ES modules with no build step, so its entry points
# are a syntax check and the Node test runner; both are part of `lint` and
# `test`. `package` is the build entry: the only way an installable artifact is
# produced. Nothing here publishes.

SHELL := /bin/sh
GO ?= go
NODE ?= node
ARTIFACT_DIR ?= dist

.PHONY: all build package verify fmt-check vet js-check lint test js-test integration coverage go-coverage js-coverage clean

all: lint test

build:
	$(GO) build ./...

# package writes the extension package kos-sdk produces and its digest sidecar.
package:
	$(GO) run ./cmd/package -output $(ARTIFACT_DIR)

verify: fmt-check vet js-check

fmt-check:
	@unformatted=$$(gofmt -l $$(git ls-files '*.go')); \
	if [ -n "$$unformatted" ]; then \
		echo "gofmt required for:"; echo "$$unformatted"; exit 1; \
	fi

vet:
	$(GO) vet ./...

js-check:
	@for file in $$(git ls-files '*.js'); do $(NODE) --check "$$file" || exit 1; done

lint: verify

test: js-test
	$(GO) test ./...

js-test:
	$(NODE) --test tests/shell/*.test.js tests/acceptance/*/*.test.js

# coverage is the merge gate CI runs. Both halves count unit coverage only: the
# Go run is scoped to this repository's unit packages, and the Node run's
# denominator is the assets the window ships. coverage-check reads the raw
# profiles, prints each file's numerator and denominator, and judges the exact
# ratio, so a figure that would round up to the threshold cannot pass.
COVERAGE_MIN ?= 80
COVERAGE_DIR ?= build/coverage
COVERAGE_ASSETS_DIR ?= $(CURDIR)/assets
GO_UNIT_PACKAGES := ./app ./internal/... ./cmd/package
GO_COVERED_PACKAGES := ./app/...,./internal/...,./cmd/package
coverage: go-coverage js-coverage

go-coverage:
	@mkdir -p $(COVERAGE_DIR)
	$(GO) test -count=1 -coverprofile=$(COVERAGE_DIR)/go.cover.out \
		-coverpkg=$(GO_COVERED_PACKAGES) $(GO_UNIT_PACKAGES)
	$(GO) run ./cmd/coverage-check -go-profile $(COVERAGE_DIR)/go.cover.out -go-min $(COVERAGE_MIN)

js-coverage:
	@mkdir -p $(COVERAGE_DIR)/node
	$(NODE) --test --experimental-test-coverage \
		--test-reporter=spec --test-reporter-destination=stdout \
		--test-reporter=lcov --test-reporter-destination=$(COVERAGE_DIR)/node/lcov.info \
		tests/shell/*.test.js tests/acceptance/*/*.test.js
	$(GO) run ./cmd/coverage-check -js-lcov $(COVERAGE_DIR)/node/lcov.info \
		-js-assets '$(COVERAGE_ASSETS_DIR)' -js-min $(COVERAGE_MIN)

# integration runs the cross-component and page-shell cases on their own. The
# coverage gate counts unit coverage only, so these cases do not execute there;
# this target keeps them running in CI and locally with named results. It
# carries no coverage threshold: it exercises behavior, it does not add hits to
# the unit figure.
integration:
	$(GO) test ./tests/... -count=1 -v

clean:
	rm -rf $(ARTIFACT_DIR) $(COVERAGE_DIR)
