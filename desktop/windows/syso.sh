#!/bin/sh
set -e
cd "$(dirname "$0")/.."
VERSION=${CAT_VERSION:-0.1.0}
WIN_VER=$(printf '%s' "$VERSION" | sed -E 's/^v?([0-9]+\.[0-9]+\.[0-9]+).*/\1/')
case "$WIN_VER" in
  [0-9]*.[0-9]*.[0-9]*) ;;
  *) WIN_VER=0.1.0 ;;
esac
ARCH=$(go env GOARCH)
WAILS=$(go list -m -f '{{.Version}}' github.com/wailsapp/wails/v3)
wails3() { env -u GOOS -u GOARCH go run "github.com/wailsapp/wails/v3/cmd/wails3@$WAILS" "$@"; }

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
wails3 generate icons -input assets/appicon.png -windowsfilename "$TMP/cat.ico" -macfilename "$TMP/cat.icns"
mkdir -p ../bin
cp "$TMP/cat.ico" ../bin/cat.ico
sed "s/@VERSION@/$WIN_VER/" windows/cat.exe.manifest > "$TMP/cat.exe.manifest"
cat > "$TMP/info.json" <<JSON
{
  "fixed": { "file_version": "$WIN_VER", "product_version": "$WIN_VER" },
  "info": {
    "0409": {
      "FileVersion": "$VERSION",
      "ProductVersion": "$VERSION",
      "FileDescription": "Cat",
      "ProductName": "Cat",
      "LegalCopyright": "MIT License"
    }
  }
}
JSON
rm -f rsrc_windows_*.syso
wails3 generate syso -arch "$ARCH" -icon "$TMP/cat.ico" -manifest "$TMP/cat.exe.manifest" \
  -info "$TMP/info.json" -out "rsrc_windows_$ARCH.syso"
echo "generated desktop/rsrc_windows_$ARCH.syso"
