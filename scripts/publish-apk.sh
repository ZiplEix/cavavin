#!/usr/bin/env bash
set -euo pipefail

if [ $# -lt 2 ]; then
  echo "Usage: $0 <SERVER_URL> <ADMIN_USERNAME> [CHANGELOG]"
  echo "Example: $0 https://cave.mondomaine.fr baptiste \"Mode portrait + OTA\""
  exit 1
fi

SERVER_URL="${1%/}"
ADMIN_USER="$2"
CHANGELOG="${3:-}"

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
GRADLE_FILE="$ROOT_DIR/android/app/build.gradle.kts"
KEYSTORE_PROPS="$ROOT_DIR/android/keystore.properties"

if [ ! -f "$KEYSTORE_PROPS" ]; then
  echo "ERROR: $KEYSTORE_PROPS not found. Create a release keystore first so tablets can update seamlessly."
  exit 1
fi

VERSION_CODE="$(grep -E '^[[:space:]]*versionCode[[:space:]]*=' "$GRADLE_FILE" | head -n1 | sed -E 's/.*=[[:space:]]*([0-9]+).*/\1/')"
VERSION_NAME="$(grep -E '^[[:space:]]*versionName[[:space:]]*=' "$GRADLE_FILE" | head -n1 | sed -E 's/.*"([^"]+)".*/\1/')"

if [ -z "$VERSION_CODE" ] || [ -z "$VERSION_NAME" ]; then
  echo "ERROR: Could not parse versionCode/versionName from $GRADLE_FILE"
  exit 1
fi

echo "==> Building signed release APK v${VERSION_NAME} (code ${VERSION_CODE})..."
export JAVA_HOME="${JAVA_HOME:-/opt/homebrew/opt/openjdk@17/libexec/openjdk.jdk/Contents/Home}"
export ANDROID_HOME="${ANDROID_HOME:-$HOME/Library/Android/sdk}"
export PATH="$JAVA_HOME/bin:$PATH"

(cd "$ROOT_DIR/android" && ./gradlew assembleRelease)

APK_PATH="$ROOT_DIR/android/app/build/outputs/apk/release/app-release.apk"
if [ ! -f "$APK_PATH" ]; then
  echo "ERROR: Signed APK not found at $APK_PATH"
  exit 1
fi

if [ -z "${ADMIN_PASSWORD:-}" ]; then
  read -r -s -p "Mot de passe admin ($ADMIN_USER) sur $SERVER_URL : " ADMIN_PASSWORD
  echo ""
fi

echo "==> Authenticating to $SERVER_URL..."
LOGIN_PAYLOAD="$(python3 -c 'import json,sys; print(json.dumps({"username": sys.argv[1], "password": sys.argv[2]}))' "$ADMIN_USER" "$ADMIN_PASSWORD")"
TOKEN="$(curl -fsS -X POST "$SERVER_URL/api/auth/login" \
  -H "Content-Type: application/json" \
  -d "$LOGIN_PAYLOAD" | python3 -c 'import json,sys; print(json.load(sys.stdin)["token"])')"

echo "==> Uploading v${VERSION_NAME} (#${VERSION_CODE}) to $SERVER_URL/api/admin/app/release..."
curl -fsS -X POST "$SERVER_URL/api/admin/app/release" \
  -H "Authorization: Bearer $TOKEN" \
  -F "version_code=$VERSION_CODE" \
  -F "version_name=$VERSION_NAME" \
  -F "changelog=$CHANGELOG" \
  -F "apk=@$APK_PATH"

echo ""
echo "==> Done! Toutes les tablettes proposeront la mise à jour v${VERSION_NAME}."
