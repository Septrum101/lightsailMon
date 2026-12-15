# Build go
FROM golang:alpine AS builder
ARG VERSION=dev

WORKDIR /build

# Cache dependencies in a separate layer
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -o lightsailMon -trimpath -ldflags "-s -w \
    -X 'github.com/Septrum101/lightsailMon/internal/config.date=$(date -Is)' \
    -X 'github.com/Septrum101/lightsailMon/internal/config.version=$VERSION' \
    " ./cmd/lightsailmon

# Release
FROM alpine
RUN apk --update --no-cache add tzdata ca-certificates
ENV TZ Asia/Shanghai

WORKDIR /app
COPY --from=builder /build/lightsailMon .
ENTRYPOINT ["/app/lightsailMon"]
