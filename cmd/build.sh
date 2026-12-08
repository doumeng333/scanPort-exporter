#!/usr/bin/env bash
set -euo pipefail

export GOARCH=${GOARCH:-amd64}
export GOOS=${GOOS:-linux}
export CGO_ENABLED=0

version=${1:-dev}

go build -trimpath -ldflags "-s -w -X main.version=${version}" -o scanPort-exporter .
chmod +x scanPort-exporter

tar -zcvf scanPort-exporter-${GOOS}-${GOARCH}-${version}.tar.gz \
  scanPort-exporter config/config.yaml config/scanPort-exporter.service README.md README-cn.md LICENSE