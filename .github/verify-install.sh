#!/bin/sh
set -eu

version=${1:?expected a published module version}
module=$(go list -find -f '{{.Module.Path}}' .)
cd "$(mktemp -d)"
go mod init example.com/consumer
go get "$module/...@$version"
test "$(go list -m -f '{{.Version}}' "$module")" = "$version"
go build -mod=readonly "$module/..."
