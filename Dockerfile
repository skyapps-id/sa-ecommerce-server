FROM golang:1.26-alpine AS build
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /bin/server  ./cmd/rest && \
    CGO_ENABLED=0 GOOS=linux go build -o /bin/migrate ./cmd/migrate && \
    CGO_ENABLED=0 GOOS=linux go build -o /bin/backup ./cmd/backup && \
    CGO_ENABLED=0 GOOS=linux go build -o /bin/admin ./cmd/admin

# Backups need pg_dump of the database's version or newer.
FROM alpine:3.22 AS rest
RUN apk add --no-cache ca-certificates tzdata postgresql17-client
COPY --from=build /bin/server  /bin/server
COPY --from=build /bin/migrate /bin/migrate
COPY --from=build /bin/backup  /bin/backup
COPY --from=build /bin/admin   /bin/admin
EXPOSE 8080
ENTRYPOINT ["/bin/server"]

FROM alpine:3.22 AS migrate
RUN apk add --no-cache ca-certificates tzdata
COPY --from=build /bin/migrate /bin/migrate
ENTRYPOINT ["/bin/migrate"]
