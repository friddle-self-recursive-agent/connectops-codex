WORKSERVICE ?= ../core_system_workservice
GO ?= go
GOTOOLCHAIN ?= auto
export GOTOOLCHAIN
export GOWORK := off

.PHONY: scheme scheme-check scheme-test
scheme:
	$(GO) -C "$(WORKSERVICE)" run ./cmd/schemegen -tool "$(CURDIR)"

scheme-check:
	$(GO) -C "$(WORKSERVICE)" run ./cmd/schemegen -tool "$(CURDIR)" -check

scheme-test: scheme-check
	$(GO) test -count=1 ./...
