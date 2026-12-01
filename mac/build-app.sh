#!/usr/bin/env bash
# Builds "Sharp Printer Setup.app" (universal, ad-hoc signed) into dist/mac/.
set -euo pipefail
cd "$(dirname "$0")"
root=..
app="$root/dist/mac/Sharp Printer Setup.app"

swift run -c release SetupCoreChecks
for arch in arm64 x86_64; do
  swift build -c release --arch "$arch" --product SharpPrinterSetup
done

rm -rf "$app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
lipo -create \
  .build/arm64-apple-macosx/release/SharpPrinterSetup \
  .build/x86_64-apple-macosx/release/SharpPrinterSetup \
  -output "$app/Contents/MacOS/SharpPrinterSetup"

cat > "$app/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key><string>Sharp Printer Setup</string>
  <key>CFBundleDisplayName</key><string>Sharp Printer Setup</string>
  <key>CFBundleIdentifier</key><string>local.sharp.printersetup</string>
  <key>CFBundleExecutable</key><string>SharpPrinterSetup</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>1.0</string>
  <key>CFBundleVersion</key><string>1</string>
  <key>LSMinimumSystemVersion</key><string>13.0</string>
  <key>NSHighResolutionCapable</key><true/>
  <key>NSAppleEventsUsageDescription</key><string>Sharp Printer Setup asks for your password only to add the printer.</string>
</dict>
</plist>
PLIST

codesign --force --deep -s - "$app"
(cd "$root/dist/mac" && rm -f "Sharp Printer Setup.zip" && ditto -c -k --keepParent "Sharp Printer Setup.app" "Sharp Printer Setup.zip")
echo "Built: $app"
