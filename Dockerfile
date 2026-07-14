# Use the official Golang image as the base
FROM golang:1.24-alpine AS builder

RUN apk update && apk add --no-cache tzdata
# Set environment variables
ENV CGO_ENABLED=0 \
    GOOS=linux \
    GOARCH=amd64

WORKDIR /build

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN go build -o app ./cmd/server


# Final Lightweight Image
FROM alpine:3.21 AS final

# install make + curl
RUN apk update && apk add --no-cache make curl

# install migrate cli
RUN curl -L https://github.com/golang-migrate/migrate/releases/download/v4.17.1/migrate.linux-amd64.tar.gz -o migrate.tar.gz && \
    tar -xzf migrate.tar.gz && \
    mv migrate /usr/local/bin/migrate && \
    rm migrate.tar.gz

# Copy full build context (for Makefile + migrations)
COPY --from=builder /build /build

# add binary to PATH
COPY --from=builder /build/app /bin/app

WORKDIR /build

EXPOSE 6060
EXPOSE 6660

CMD ["sh", "-c", "make migrate_up && /bin/app"]
