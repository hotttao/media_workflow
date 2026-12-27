FROM golang:1.26-alpine AS builder
RUN apk add --no-cache git ca-certificates
ENV GOPROXY=https://goproxy.cn,direct
ENV GOSUMDB=off
WORKDIR /workspace
COPY internal/hertz_gen/go.mod internal/hertz_gen/go.sum internal/hertz_gen/
COPY internal/go.mod internal/go.sum internal/
COPY workflow/go.mod workflow/go.sum workflow/
RUN cd workflow && GOWORK=off go mod download
COPY internal/hertz_gen/ internal/hertz_gen/
COPY internal/hertz_infra/ internal/hertz_infra/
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
