# Stage 1: Build
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS builder

ARG TARGETOS
ARG TARGETARCH

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" \
    -o /out/lofimixin ./cmd/server

# Stage 2: Runtime
FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata && \
    adduser -D -h /app lofimixin

WORKDIR /app
COPY --from=builder /out/lofimixin ./lofimixin

USER lofimixin

# Default config and tracks; mount your own via volumes if preferred
COPY config.yaml ./config.yaml
COPY data/ ./data

EXPOSE 8080

ENTRYPOINT ["./lofimixin", "--config", "/app/config.yaml"]
