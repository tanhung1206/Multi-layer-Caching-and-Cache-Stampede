# Bước 1: biên dịch
FROM golang:1.27.5-alpine3.25 AS build
WORKDIR /src
# Copy go.mod/go.sum trước để Docker cache lại bước tải thư viện.
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -o /out/ ./cmd/server ./cmd/measure

# Image đo benchmark: k6 và chương trình điều khiển k6
FROM alpine:3.25.1 AS measure
COPY --from=grafana/k6:2.4.0 /usr/bin/k6 /usr/local/bin/k6
COPY --from=build /out/measure /usr/local/bin/measure
COPY bench /bench
CMD ["measure"]

# Image backend, chỉ chứa file binary
FROM alpine:3.25.1 AS server
RUN adduser -D -H app
COPY --from=build /out/server /usr/local/bin/server
USER app
CMD ["server"]
