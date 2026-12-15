# Client Edition golden path: build the selected edition as one static binary.
FROM golang:1.27-alpine AS build
WORKDIR /src
RUN apk add --no-cache ca-certificates tzdata
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=${TARGETARCH:-amd64} go build -trimpath -ldflags='-s -w -buildid=' -o /out/hydro ./cmd/hydro

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata && \
    addgroup -g 10001 -S hydrogo && \
    adduser -u 10001 -S hydrogo -G hydrogo -s /sbin/nologin && \
    mkdir -p /app/data /app/data/media && \
    chown -R 10001:10001 /app
COPY --from=build /out/hydro /hydro
USER 10001:10001
WORKDIR /app
VOLUME ["/app/data"]
EXPOSE 8080
ENTRYPOINT ["/hydro"]
CMD ["serve"]
