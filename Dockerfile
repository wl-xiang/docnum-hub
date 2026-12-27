# syntax=docker/dockerfile:1
# 默认保留官方镜像名；内网构建可通过 --build-arg 传入镜像加速前缀，例如：
# --build-arg NODE_IMAGE=docker.m.daocloud.io/library/node:22-alpine
ARG NODE_IMAGE=node:22-alpine
ARG GO_IMAGE=golang:1.27-alpine
ARG RUNTIME_IMAGE=alpine:3.20

FROM ${NODE_IMAGE} AS webbuild
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM ${GO_IMAGE} AS gobuild
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY migrations/ migrations/
COPY web/embed.go web/embed.go
COPY --from=webbuild /src/web/dist web/dist
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath \
    -ldflags "-s -w -X main.version=0.1.0 -X main.gitCommit=docker" \
    -o /out/docnumhub ./cmd/docnumhub

FROM ${RUNTIME_IMAGE}
RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S app && adduser -S -G app app \
    && mkdir -p /app/data && chown -R app:app /app
WORKDIR /app
COPY --from=gobuild /out/docnumhub /app/docnumhub
USER app
EXPOSE 8080
VOLUME ["/app/data"]
ENTRYPOINT ["/app/docnumhub"]
CMD ["--config", "/app/data/config.json", "--data-dir", "/app/data", "--listen", "0.0.0.0:8080"]
