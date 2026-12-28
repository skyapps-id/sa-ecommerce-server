FROM golang:1.26-alpine AS build
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /bin/server  ./cmd/rest && \
    CGO_ENABLED=0 GOOS=linux go build -o /bin/migrate ./cmd/migrate

FROM alpine:3.20 AS rest
RUN apk add --no-cache ca-certificates tzdata
COPY --from=build /bin/server  /bin/server
COPY --from=build /bin/migrate /bin/migrate
EXPOSE 8080
ENTRYPOINT ["/bin/server"]

FROM alpine:3.20 AS migrate
RUN apk add --no-cache ca-certificates tzdata
COPY --from=build /bin/migrate /bin/migrate
ENTRYPOINT ["/bin/migrate"]
