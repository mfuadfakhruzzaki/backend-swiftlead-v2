FROM golang:1.27-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /api ./cmd/api

FROM alpine:3.23
RUN apk add --no-cache ca-certificates tzdata
COPY --from=builder /api /api
USER 65532:65532
EXPOSE 8080
HEALTHCHECK --interval=15s --timeout=4s --start-period=20s --retries=4 CMD wget -qO- http://127.0.0.1:8080/ready || exit 1
ENTRYPOINT ["/api"]
