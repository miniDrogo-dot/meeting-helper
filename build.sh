#!/bin/sh
# Cross-builds the Windows program on Linux. Usage: ./build.sh OUTDIR [go build tags]
set -e
cd "$(dirname "$0")"
OUT=$1; TAGS=$2
x86_64-w64-mingw32-windres -I packaging -i packaging/app.rc -O coff -o rsrc_windows_amd64.syso
export GOOS=windows GOARCH=amd64 CGO_ENABLED=1 CC=x86_64-w64-mingw32-gcc-posix CXX=x86_64-w64-mingw32-g++-posix
mkdir -p "$OUT/assets"
go build -trimpath -tags "$TAGS" -ldflags "-s -w -H windowsgui -extldflags=-static-libgcc" -o "$OUT/MeetingHelper.exe" .
LIB=$(go list -m -f '{{.Dir}}' github.com/k2-fsa/sherpa-onnx-go-windows/v2)/lib/x86_64-pc-windows-gnu
cp -f "$LIB/onnxruntime.dll" "$LIB/sherpa-onnx-c-api.dll" "$OUT/"
cp -f assets/* "$OUT/assets/"
