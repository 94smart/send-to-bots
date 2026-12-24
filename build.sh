#!/bin/sh
# 在 Mac 上构建 send-to-bots 通用二进制（Apple 芯片 + Intel）
set -eu
cd "$(dirname "$0")"

GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o send-to-bots-arm64 .
GOOS=darwin GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o send-to-bots-amd64 .

if command -v lipo >/dev/null 2>&1; then
  lipo -create -output send-to-bots send-to-bots-arm64 send-to-bots-amd64
  rm send-to-bots-arm64 send-to-bots-amd64
  echo "已构建通用二进制: ./send-to-bots"
else
  echo "没有 lipo，保留两个单架构二进制: send-to-bots-arm64 / send-to-bots-amd64"
fi
