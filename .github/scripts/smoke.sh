#!/usr/bin/env bash
# Start an image the way production does, without secrets, and wait until it reports healthy.
# Catches images that are broken on their own: missing files, crashes at start, failed migrations, an OCR
# that cannot read, a parser that sends anything but its own telemetry.
#
#   smoke.sh <backend|parser> <image>
set -euo pipefail

app=${1:?usage: smoke.sh <backend|parser> <image>}
image=${2:?usage: smoke.sh <backend|parser> <image>}
network=finchie-smoke

cleanup() {
    local status=$?
    if [ "$status" -ne 0 ] && docker inspect smoke >/dev/null 2>&1; then
        echo "--- smoke container logs"
        docker logs smoke 2>&1 | tail -50 || true
    fi
    docker rm -f smoke smoke-postgres smoke-capture smoke-otel >/dev/null 2>&1 || true
    docker network rm "$network" >/dev/null 2>&1 || true
    exit "$status"
}
trap cleanup EXIT

# wait_for <description> <command...>: retry for about a minute.
wait_for() {
    local what=$1
    shift
    for _ in $(seq 1 30); do
        if "$@" >/dev/null 2>&1; then
            echo "$app: $what"
            return 0
        fi
        sleep 2
    done
    echo "::error::$app: timed out waiting until $what"
    return 1
}

docker network create "$network" >/dev/null

case "$app" in
    parser)
        # The parser sends nothing but its own telemetry (OTel), to its collector. So tcpdump watches the network it
        # runs in, from before it starts, through an OCR read, to 30 quiet seconds after: a library that reports
        # usage or downloads anything as it runs fails here, unless it waits longer than that.
        docker run -d --name smoke-otel --network "$network" debian:trixie-slim sleep 3600 >/dev/null
        otel=$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' smoke-otel)
        # Besides the collector, only its own health checks, over the loopback, and the kernel's IPv6 solicitations,
        # which never leave the link.
        watched="(ip or ip6) and not host $otel and not ((host 127.0.0.1 or host ::1) and port 50051)"
        watched+=" and not dst net ff02::/16"
        docker run -d --name smoke-capture --network "$network" debian:trixie-slim sh -c "set -e
      apt-get update -qq && apt-get install -qq --no-install-recommends tcpdump >/dev/null
      exec tcpdump -i any -nn -l '$watched'" >/dev/null
        wait_for "tcpdump watches its network" sh -c 'docker logs smoke-capture 2>&1 | grep -q "listening on"'
        docker run -d --name smoke --network container:smoke-capture \
            -e OTEL_EXPORTER_OTLP_ENDPOINT="http://$otel:4317" "$image" >/dev/null
        wait_for "gRPC health reports SERVING" docker exec smoke python -m finchie_parser.healthcheck
        # The tests replace the OCR engine: its models download on first use, and the tests refuse the network.
        # So here the real one reads a page that carries its text only as an image, as HSBC's descriptions are.
        # The image has to hold the models already, or fetching them shows below. With its telemetry on,
        # onnxruntime would also keep a device ID in a home directory that exists.
        docker exec -i smoke python - <<'PY'
import io
import os
import sys
import tempfile
import time
from pathlib import Path

from PIL import Image, ImageDraw, ImageFont

from finchie_parser.ocr import RapidOcr
from finchie_parser.pdf import PdfDocument

home = os.environ["HOME"] = tempfile.mkdtemp()

# Drawn at 3 pixels a point, so 9 pt text stays sharp, on a 4 x 1 inch page.
lines = ["2026/12/12 STARBUCKS TAIPEI 1,234", "2026/12/13 AMAZON MARKETPLACE 56,789"]
tops = [40, 100]
page = Image.new("RGB", (864, 216), "white")
draw = ImageDraw.Draw(page)
for text, top in zip(lines, tops, strict=True):
    draw.text((30, top), text, fill="black", font=ImageFont.load_default(size=27))
pdf = io.BytesIO()
page.save(pdf, "PDF", resolution=216)

read = RapidOcr().read_column(PdfDocument("smoke.pdf", pdf.getvalue()), 0, 0, 288)
if [line.text for line in read] != lines:
    sys.exit(f"::error::parser: OCR read {[line.text for line in read]}, not {lines}")
for line, top in zip(read, tops, strict=True):
    if abs(line.top - top / 3) > 3:
        sys.exit(f"::error::parser: OCR placed {line.text!r} {line.top:.1f} pt from the top, drawn at {top / 3:.1f}")
if kept := sorted(str(path.relative_to(home)) for path in Path(home).rglob("*")):
    sys.exit(f"::error::parser: onnxruntime's telemetry is on: it kept {kept} in the home directory")
# Quiet, as a running parser is between requests: a library may report a while after it loads (onnxruntime
# did after about 8 seconds).
time.sleep(30)
PY
        echo "parser: OCR reads a page of images, with onnxruntime's telemetry off"
        # A datagram to TEST-NET-1 (RFC 5737), which nothing answers: tcpdump has to show it, or its silence about
        # the rest proves nothing.
        docker exec smoke python -c \
            "import socket; socket.socket(socket.AF_INET, socket.SOCK_DGRAM).sendto(b'smoke', ('192.0.2.1', 9))"
        sleep 1
        sent=$(docker logs smoke-capture 2>/dev/null)
        if ! grep -q '> 192\.0\.2\.1\.9:' <<<"$sent"; then
            echo "::error::parser: tcpdump did not show a datagram sent to 192.0.2.1, so it cannot vouch for the rest"
            exit 1
        fi
        if sent=$(grep -v -F 192.0.2.1 <<<"$sent"); then
            echo "::error::parser: sent something besides its OTel (to $otel):"
            head -20 <<<"$sent"
            exit 1
        fi
        echo "parser: sends nothing but its OTel"
        ;;
    backend)
        # The backend applies migrations at startup and /healthz pings the database, so it needs a real one.
        docker run -d --name smoke-postgres --network "$network" \
            -e POSTGRES_USER=finchie -e POSTGRES_PASSWORD=finchie -e POSTGRES_DB=finchie \
            "$(sed -n 's/^ *image: *\(postgres:.*\)$/\1/p' "$(dirname "$0")/../../compose.yaml")" >/dev/null
        # Over TCP: during initdb the server only listens on its Unix socket.
        wait_for "postgres accepts TCP connections" docker exec smoke-postgres pg_isready -h 127.0.0.1 -U finchie
        docker run -d --name smoke --network "$network" -p 127.0.0.1:8080:8080 \
            -e "BACKEND_DATABASE_URL=postgres://finchie:finchie@smoke-postgres:5432/finchie?sslmode=disable" \
            -e BACKEND_PARSER_ADDR=parser:50051 \
            "$image" >/dev/null
        wait_for "/healthz answers ok" curl -fsS http://127.0.0.1:8080/healthz
        # Any app route gets the embedded web app's shell, which loads its scripts from /_app/.
        if ! grep -q '/_app/immutable/' <<<"$(curl -fsS http://127.0.0.1:8080/statements)"; then
            echo "::error::backend: the web app is not embedded (no /_app/ scripts in the page)"
            exit 1
        fi
        echo "backend: serves the web app"
        ;;
    *)
        echo "unknown app: $app (expected backend or parser)" >&2
        exit 2
        ;;
esac
