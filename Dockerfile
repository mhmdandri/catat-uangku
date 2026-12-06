FROM golang:1.25.4-alpine AS builder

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
COPY --from=builder /out/catat-uangku /app/catat-uangku
RUN mkdir -p /app/uploads/attachments /app/uploads/avatars && chown -R app:app /app
USER app
EXPOSE 8080
ENTRYPOINT ["/app/catat-uangku"]
