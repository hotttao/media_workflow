HERTZ_GEN := internal/hertz_gen
GO_PREFIX := media_agent
HERTZ_GEN_MODULE := $(GO_PREFIX)/$(HERTZ_GEN)
HERTZ_GEN_MODEL := $(HERTZ_GEN_MODULE)/model
IDL_APPS := $(if $(SERVICE),$(filter $(SERVICES),$(SERVICE)),$(SERVICES))
BIZ_PROTOS = $(if $(IDL_APPS),$(shell cd idl && find $(IDL_APPS) -type f -name '*.proto' | sort))
HZ ?= hz
HZ_TEMPLATES := $(abspath $(dir $(lastword $(MAKEFILE_LIST)))/../internal/templates/server/hertz.yaml)
PROTOC ?= protoc

.PHONY: idl hz-model hz-client hz-update hz-gen swagger-gen pb-config pb-grpc
.NOTPARALLEL: idl hz-gen
idl: hz-model hz-client
hz-gen: idl hz-update

.PHONY: check-idl
check-idl:
	@test -n "$(IDL_APPS)" || { echo "请选择后端服务"; exit 1; }
	@if [ -z "$(BIZ_PROTOS)" ]; then echo "没有业务 proto，跳过代码生成"; fi

hz-model: check-idl
	@set -e; cd $(HERTZ_GEN); for p in $(BIZ_PROTOS); do \
		echo ">> hz model $$p"; \
		$(HZ) model --module $(HERTZ_GEN_MODULE) --model_dir model \
			--idl ../../idl/$$p --proto_path=../../idl; \
	done
	@gofmt -w $(HERTZ_GEN)/model
hz-client: check-idl
	@set -e; cd $(HERTZ_GEN); for p in $(BIZ_PROTOS); do \
		grep -Eq '^[[:space:]]*service[[:space:]]' ../../idl/$$p || continue; \
		echo ">> hz client $$p"; \
		$(HZ) client --module $(HERTZ_GEN_MODULE) --client_dir=$${p%%/*} \
			--idl ../../idl/$$p --proto_path=../../idl --use $(HERTZ_GEN_MODEL); \
	done

# ServerSuite registers /health. Keep the IDL clients without a second HTTP registration.
hz-update: check-idl
	@set -e; for p in $(filter-out %/health.proto,$(BIZ_PROTOS)); do \
		grep -Eq '^[[:space:]]*service[[:space:]]' idl/$$p || continue; \
		(svc=$${p%%/*}; target=$$svc; if [ "$$svc" = assets ]; then target=legacy/assets; fi; cd "$$target" && $(HZ) update --module $(GO_PREFIX)/$$svc --idl $(abspath idl)/$$p --proto_path $(abspath idl) \
			--use $(HERTZ_GEN_MODEL) --customize_package "$(HZ_TEMPLATES)" --sort_router); \
	done
swagger-gen: check-idl
	@set -e; for app in $(IDL_APPS); do \
		files=$$(find idl/$$app -name '*.proto' ! -name test.proto | sort); \
		[ -n "$$files" ] || continue; \
		target=$$app; if [ "$$app" = assets ]; then target=legacy/assets; fi; mkdir -p $$target/swagger; \
		$(PROTOC) --proto_path=idl --openapi_out=$$target/swagger --openapi_opt=naming=proto $$files; \
	done

pb-config:
	$(PROTOC) --proto_path=idl --go_out=$(HERTZ_GEN) --go_opt=module=$(HERTZ_GEN_MODULE) config/config.proto
pb-grpc:
	@test -n "$(PROTO)" || { echo "请指定 PROTO=external/xxx.proto"; exit 1; }
	$(PROTOC) --proto_path=idl --go_out=$(HERTZ_GEN) --go_opt=module=$(HERTZ_GEN_MODULE) \
		--go-grpc_out=$(HERTZ_GEN) --go-grpc_opt=module=$(HERTZ_GEN_MODULE) $(PROTO)
