#!/bin/sh
# Build JustNovel.app from the Rust binary and the icon in resources/.
set -eu
cd "$(dirname "$0")/.."

cargo build --release

APP="build/JustNovel.app"
rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"

cp target/release/justnovel "$APP/Contents/MacOS/JustNovel"
cp resources/icon.png "$APP/Contents/Resources/icon.png"

# A Finder/Dock icon when the tools can make one; the app also sets its icon
# at run time, so the bundle is still complete without it. sips cannot write
# .icns from a transparent PNG directly, so build the iconset and let
# iconutil pack it.
if command -v sips >/dev/null 2>&1 && command -v iconutil >/dev/null 2>&1; then
    ICONSET=$(mktemp -d)/AppIcon.iconset
    mkdir -p "$ICONSET"
    while read -r size name; do
        sips -z "$size" "$size" resources/icon.png --out "$ICONSET/$name.png" >/dev/null 2>&1 || true
    done <<'ICONS'
16 icon_16x16
32 icon_16x16@2x
32 icon_32x32
64 icon_32x32@2x
128 icon_128x128
256 icon_128x128@2x
256 icon_256x256
512 icon_256x256@2x
512 icon_512x512
1024 icon_512x512@2x
ICONS
    iconutil -c icns "$ICONSET" -o "$APP/Contents/Resources/AppIcon.icns" >/dev/null 2>&1 || rm -f "$APP/Contents/Resources/AppIcon.icns"
    rm -rf "$(dirname "$ICONSET")"
fi

VERSION=$(sed -n 's/^version = "\(.*\)"/\1/p' Cargo.toml | head -1)
if [ -z "$VERSION" ]; then VERSION=0.0.0; fi

cat > "$APP/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key><string>JustNovel</string>
  <key>CFBundleDisplayName</key><string>JustNovel</string>
  <key>CFBundleIdentifier</key><string>dev.justnovel.app</string>
  <key>CFBundleExecutable</key><string>JustNovel</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>$VERSION</string>
  <key>CFBundleVersion</key><string>$VERSION</string>
  <key>LSMinimumSystemVersion</key><string>13.0</string>
  <key>NSHighResolutionCapable</key><true/>
  <key>NSHumanReadableCopyright</key><string>© JustNovel</string>
</dict>
</plist>
PLIST

if [ -f "$APP/Contents/Resources/AppIcon.icns" ]; then
    /usr/libexec/PlistBuddy -c "Add :CFBundleIconFile string AppIcon" "$APP/Contents/Info.plist" >/dev/null
fi

# Local builds are ad-hoc signed by default. Set CODESIGN_IDENTITY to a
# Developer ID for a release build (and notarize the result separately).
if command -v codesign >/dev/null 2>&1; then
    SIGN_ID="${CODESIGN_IDENTITY:--}"
    if [ "$SIGN_ID" = "-" ]; then
        codesign --force --deep --sign - "$APP" >/dev/null 2>&1 || true
    else
        codesign --force --deep --options runtime --timestamp --sign "$SIGN_ID" "$APP"
    fi
fi

echo "$APP"
