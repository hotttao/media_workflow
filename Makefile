# The legacy asset service lives under legacy/ but its IDL package is assets.
.DEFAULT_GOAL := test
SERVICES := workflow assets
ifneq ($(filter $(SERVICES),$(MAKECMDGOALS)),)
SERVICE := $(filter $(SERVICES),$(MAKECMDGOALS))
$(SERVICE): ;
endif
include deploy/idl.mk

.PHONY: test
test:
	go test ./harness/... ./internal/... ./internal/hertz_gen/... ./media-cli/... ./legacy/assets/... ./worker/... ./workflow/...
