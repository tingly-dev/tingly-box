#!/usr/bin/env bash
# Offline regression test: no registry writes or credentials.
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
mkdir -p "$WORK/scripts" "$WORK/bin" "$WORK/state"
cp "$ROOT/.github/scripts/npm-publish-platforms.sh" "$WORK/scripts/"
export STATE="$WORK/state"
cat > "$WORK/bin/npm" <<'STUB'
#!/usr/bin/env bash
name="${2%@*}"
if [ -f "$STATE/$name" ]; then echo 1.2.3; else exit 1; fi
STUB
cat > "$WORK/scripts/npm-oidc-check.sh" <<'STUB'
#!/usr/bin/env bash
[ "$1" != missing-oidc ]
STUB
cat > "$WORK/scripts/npm-publish.sh" <<'STUB'
#!/usr/bin/env bash
name="$(basename "$3")"
case "$name" in
  failed-upload) exit 1 ;;
  invisible) exit 0 ;;
  *) touch "$STATE/$name" ;;
esac
STUB
printf '#!/usr/bin/env bash\nexit 0\n' > "$WORK/bin/sleep"
chmod +x "$WORK/bin/"* "$WORK/scripts/"*
export PATH="$WORK/bin:$PATH"
for name in existing healthy missing-oidc failed-upload invisible; do
  mkdir -p "$WORK/$name"
  printf '{"name":"%s","version":"1.2.3"}\n' "$name" > "$WORK/$name/package.json"
done
touch "$STATE/existing"
"$WORK/scripts/npm-publish-platforms.sh" 1.2.3 latest \
  "$WORK/existing" "$WORK/healthy" "$WORK/missing-oidc" "$WORK/failed-upload" "$WORK/invisible" > "$WORK/ready"
printf 'existing\nhealthy\n' > "$WORK/expected"
diff -u "$WORK/expected" "$WORK/ready"
echo "PASS: existing and healthy platforms retained; OIDC, upload and visibility failures omitted"
