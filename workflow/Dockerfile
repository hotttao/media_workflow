FROM golang:1.26-alpine AS builder
RUN apk add --no-cache git ca-certificates
ENV GOPROXY=https://goproxy.cn,direct
ENV GOSUMDB=off
WORKDIR /workspace
COPY hertz_gen/go.mod hertz_gen/go.sum hertz_gen/
COPY hertz_infra/go.mod hertz_infra/go.sum hertz_infra/
COPY workflow/go.mod workflow/go.sum workflow/
RUN cd workflow && GOWORK=off go mod download
COPY hertz_gen/ hertz_gen/
COPY hertz_infra/ hertz_infra/
COPY workflow/ workflow/
RUN --mount=type=cache,target=/root/.cache/go-build cd workflow && GOWORK=off CGO_ENABLED=0 go build -o /out/workflow .
RUN --mount=type=cache,target=/root/.cache/go-build cd workflow && GOWORK=off CGO_ENABLED=0 go build -o /out/workflow_internal_worker ./cmd/internal_worker
RUN --mount=type=cache,target=/root/.cache/go-build cd workflow && GOWORK=off CGO_ENABLED=0 go build -o /out/workflow_managed_worker ./cmd/managed_worker

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=builder /out/workflow /app/workflow
COPY --from=builder /out/workflow_internal_worker /app/workflow_internal_worker
COPY --from=builder /out/workflow_managed_worker /app/workflow_managed_worker
COPY workflow/migrations/ /app/migrations/
COPY workflow/conf/ /app/conf/
EXPOSE 8002
ENTRYPOINT ["/app/workflow"]
