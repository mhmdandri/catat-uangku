FROM golang:1.26-alpine AS builder

WORKDIR /src
RUN apk add --no-cache ca-certificates git
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/catat-uangku .

FROM alpine:3.23
RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S app && adduser -S -G app app
WORKDIR /app
COPY --from=builder --chown=app:app /out/catat-uangku /app/catat-uangku
RUN chmod 0550 /app/catat-uangku \
    && mkdir -p /app/uploads/attachments /app/uploads/avatars \
    && chown -R app:app /app \
    && chmod 0750 /app/uploads /app/uploads/attachments /app/uploads/avatars
USER app
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
    CMD ["/app/catat-uangku", "-healthcheck"]
ENTRYPOINT ["/app/catat-uangku"]
