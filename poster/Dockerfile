FROM golang:1.25.3-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/donposter ./cmd/poster \
    && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/donposter-migrate ./cmd/migrate

FROM alpine:3.23
RUN addgroup -S -g 10001 app && adduser -S -D -H -u 10001 -G app app \
    && mkdir -p /data/uploads && chown -R 10001:10001 /data
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/ /usr/local/bin/
USER 10001:10001
WORKDIR /data
EXPOSE 8091
ENTRYPOINT ["/usr/local/bin/donposter"]
CMD ["-addr", "0.0.0.0:8091", "-uploads", "/data/uploads"]
