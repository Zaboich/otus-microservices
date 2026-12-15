# Сборка сервиса и CLI migrate для Job с миграциями.
FROM golang:1.27-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

# Драйверы базы данных в migrate включаются тегом сборки, поэтому собирается
# только вариант с PostgreSQL.
RUN CGO_ENABLED=0 go install -trimpath -ldflags="-s -w" -tags 'postgres' \
    github.com/golang-migrate/migrate/v4/cmd/migrate@v4.20.1

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/user-service ./cmd/user-service

FROM alpine:3.24.2

RUN addgroup -S -g 10001 app && adduser -S -u 10001 -G app app
COPY --from=build /out/user-service /usr/local/bin/user-service
COPY --from=build /go/bin/migrate /usr/local/bin/migrate
COPY migrations /app/migrations

USER 10001:10001
EXPOSE 8000
ENTRYPOINT ["/usr/local/bin/user-service"]
