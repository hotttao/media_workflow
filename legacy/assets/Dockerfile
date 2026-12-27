FROM golang:1.26-alpine AS builder
RUN apk add --no-cache git ca-certificates
ENV GOPROXY=https://goproxy.cn,direct
ENV GOSUMDB=off
WORKDIR /workspace
COPY internal/hertz_gen/go.mod internal/hertz_gen/go.sum internal/hertz_gen/
COPY internal/go.mod internal/go.sum internal/
COPY legacy/assets/go.mod legacy/assets/go.sum legacy/assets/
RUN cd legacy/assets && GOWORK=off go mod download
COPY internal/hertz_gen/ internal/hertz_gen/
COPY internal/hertz_infra/ internal/hertz_infra/
COPY internal/objectstorage/ internal/objectstorage/
COPY legacy/assets/ legacy/assets/
RUN --mount=type=cache,target=/root/.cache/go-build cd legacy/assets && GOWORK=off CGO_ENABLED=0 go build -o /out/assets .

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=builder /out/assets /app/assets
COPY legacy/assets/migrations/ /app/migrations/
COPY legacy/assets/conf/ /app/conf/
EXPOSE 8003
ENTRYPOINT ["/app/assets"]
