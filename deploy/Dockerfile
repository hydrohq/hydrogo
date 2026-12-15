# Multi-stage reproducible Docker build for HydroGo
FROM node:24-alpine AS admin-builder
WORKDIR /src
COPY admin/package.json admin/package-lock.json ./admin/
RUN npm ci --prefix admin --no-audit --no-fund
COPY admin ./admin
RUN npm run build --prefix admin

FROM golang:1.27-alpine AS builder

WORKDIR /src
RUN apk add --no-cache git ca-certificates tzdata

COPY go.mod go.sum ./
RUN go mod download && go mod verify

COPY . .
COPY --from=admin-builder /src/admin/dist ./internal/adminui/dist
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
    -trimpath \
    -ldflags="-s -w -buildid=" \
    -o /bin/hydro \
    ./cmd/hydro

# Production runner image (minimal scratch/alpine with non-root security)
FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata curl && \
    addgroup -g 10001 -S hydrogo && \
    adduser -u 10001 -S hydrogo -G hydrogo -s /sbin/nologin && \
    mkdir -p /var/lib/hydrogo /srv/static && \
    chown -R hydrogo:hydrogo /var/lib/hydrogo /srv/static

COPY --from=builder /bin/hydro /usr/local/bin/hydro
COPY deploy/entrypoint.sh /usr/local/bin/hydro-entrypoint
RUN chmod 0555 /usr/local/bin/hydro-entrypoint

USER 10001:10001
WORKDIR /var/lib/hydrogo

EXPOSE 8080

ENTRYPOINT ["/usr/local/bin/hydro-entrypoint"]
CMD ["serve"]
