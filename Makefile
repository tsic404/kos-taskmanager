# Local entry points for the run view. CI runs `lint`, `test` and `package`, one
# step per target.
#
# The browser shell is plain ES modules with no build step, so its entry points
# are a syntax check and the Node test runner; both are part of `lint` and
# `test`. `package` is the build entry: the only way an installable artifact is
# produced. Nothing here publishes.

SHELL := /bin/sh
GO ?= go
NODE ?= node
ARTIFACT_DIR ?= dist

.PHONY: all build package verify fmt-check vet js-check lint test js-test acceptance integration coverage go-coverage js-coverage clean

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

# coverage is the merge gate CI runs: it re-runs both suites with coverage on
# and fails when production coverage falls below COVERAGE_MIN. Both gates count
# unit coverage only. The Go run is scoped to this repository's unit packages
# (./app ./internal/... ./cmd/package) driven by the in-process unit tests, so no
# fixture-driven acceptance harness inflates the number. The Node run excludes
# tests/ so the threshold judges the assets the window ships, not the cases, and
# coverage-check fails if the run never loaded a shipped asset. coverage-check
# prints each file's numerator and denominator so the figure is reproducible from
# the raw reports rather than a bare number.
COVERAGE_MIN ?= 80
COVERAGE_DIR ?= build/coverage
# The Node denominator is every .js asset under the window's assets directory,
# walked recursively by coverage-check: the same set packaging enumerates. A
# fixed list would let a newly added asset stay off the denominator; walking the
# tree means a new asset enters it and, if the test run never loads it, fails the
# gate. The path is absolute because coverage-check runs from its own directory.
COVERAGE_ASSETS_DIR ?= $(CURDIR)/assets
coverage: go-coverage js-coverage

# go-coverage gates this repository's production Go on unit statement coverage.
# coverage-check reads the raw profile, merges the duplicate blocks a multi-package
# run appends, and judges the exact covered/total counts, not a rounded percentage.
go-coverage:
	@mkdir -p $(COVERAGE_DIR)
	$(GO) test -coverprofile=$(COVERAGE_DIR)/go.cover.out \
		-coverpkg=./app/...,./internal/...,./cmd/package \
		./app ./internal/... ./cmd/package
	$(GO) run ./cmd/coverage-check -min $(COVERAGE_MIN) -go $(COVERAGE_DIR)/go.cover.out

js-coverage:
	@mkdir -p $(COVERAGE_DIR)/node
	$(NODE) --test --experimental-test-coverage \
		--test-coverage-exclude='tests/**' \
		--test-reporter=lcov --test-reporter-destination=$(COVERAGE_DIR)/node/lcov.info \
		tests/shell/*.test.js tests/acceptance/*/*.test.js > /dev/null
	$(GO) run ./cmd/coverage-check -min $(COVERAGE_MIN) \
		-js-lcov $(COVERAGE_DIR)/node/lcov.info -js-assets-dir '$(COVERAGE_ASSETS_DIR)'

acceptance:
	$(GO) test ./tests/... -count=1 -v

# integration runs the acceptance harness on its own. The coverage gate counts
# unit coverage only, so these cases no longer execute there; this target keeps
# them running in CI and locally. It carries no coverage threshold: it exists to
# exercise behavior, not to add hits to the unit figure.
integration:
	$(GO) test ./tests/... -count=1

clean:
	rm -rf $(ARTIFACT_DIR)
