#!/bin/sh
set -eu
poster_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
rating_dir=${RATINGDON_SOURCE:-"$poster_dir/.."}
target_arch=${TARGET_ARCH:-amd64}
mkdir -p "$poster_dir/bin" "$rating_dir/bin"
cd "$poster_dir"
CGO_ENABLED=0 GOOS=linux GOARCH="$target_arch" go build -trimpath -ldflags='-s -w' -o bin/donposter ./cmd/poster
CGO_ENABLED=0 GOOS=linux GOARCH="$target_arch" go build -trimpath -ldflags='-s -w' -o bin/donposter-migrate ./cmd/migrate
cd "$rating_dir"
CGO_ENABLED=0 GOOS=linux GOARCH="$target_arch" go build -trimpath -ldflags='-s -w' -o bin/feedback ./cmd/feedback
