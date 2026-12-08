FROM golang:1.26-alpine AS builder
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/scanPort-exporter .

FROM alpine:3.20
RUN apk add --no-cache ca-certificates && adduser -D -u 10001 exporter
COPY --from=builder /out/scanPort-exporter /usr/local/bin/scanPort-exporter
COPY config/config.yaml /etc/scanport/config.yaml
USER exporter
EXPOSE 9106
ENTRYPOINT ["scanPort-exporter"]
CMD ["--config_file", "/etc/scanport/config.yaml"]