# Cortex Core — multi-stage build producing a static binary on a minimal image.
FROM golang:1.26 AS build
WORKDIR /src

# Cache deps first.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
# Static binary: no libc, runs on a scratch-like base.
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" \
    -o /out/cortex-core ./cmd/server

FROM alpine:3.20
RUN apk add --no-cache ca-certificates wget && adduser -D -u 10001 cortex
USER cortex
COPY --from=build /out/cortex-core /usr/local/bin/cortex-core
EXPOSE 8742
ENTRYPOINT ["cortex-core"]
