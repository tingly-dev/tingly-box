# Lightweight runtime image installed from the published npm package.
ARG TINGLY_VERSION=latest
FROM node:20-slim

# A build ARG declared before FROM is not visible inside the stage unless it is
# redeclared. Keep it in the runtime environment as useful image metadata too.
ARG TINGLY_VERSION
ENV TINGLY_VERSION=${TINGLY_VERSION} \
    TINGLY_PORT=12580 \
    TINGLY_HOST=0.0.0.0 \
    TINGLY_DEBUG=false

RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates \
      tzdata \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --system tingly \
    && useradd --system --gid tingly --home-dir /app tingly \
    && mkdir -p /app/.tingly-box \
    && chown -R tingly:tingly /app

# Wait for the CLI and its declared Linux binary dependency (if any).
# When the Linux platform was omitted, the shim uses its release fallback.
RUN attempt=1; \
    while [ "$attempt" -le 30 ]; do \
      if META="$(npm view "tingly-box@${TINGLY_VERSION}" version optionalDependencies --json 2>/dev/null)" \
        && PIN="$(printf '%s' "$META" | node -e 'let s="";process.stdin.on("data",d=>s+=d);process.stdin.on("end",()=>{const p=JSON.parse(s);if(!p.version)process.exit(1);console.log(p.optionalDependencies?.["@tingly-dev/tingly-box-linux-x64"]||"")})')" \
        && { [ -z "$PIN" ] || npm view "@tingly-dev/tingly-box-linux-x64@$PIN" version >/dev/null 2>&1; }; then \
        echo "npm packages for ${TINGLY_VERSION} are visible"; \
        break; \
      fi; \
      if [ "$attempt" -eq 30 ]; then \
        echo "npm packages for ${TINGLY_VERSION} were not visible after 30 checks" >&2; \
        exit 1; \
      fi; \
      echo "Waiting for npm packages for ${TINGLY_VERSION} (attempt ${attempt}/30)"; \
      sleep 10; \
      attempt=$((attempt + 1)); \
    done

# Install the requested release directly with npm. pm2-runtime becomes PID 1
# later and forwards container signals to the foreground Tingly Box process.
RUN npm install --global \
      npm@10.8.2 \
      pm2@7.0.1 \
      "tingly-box@${TINGLY_VERSION}" \
    && npm cache clean --force

WORKDIR /app
ENV HOME=/app

# Run the installed CLI as the same unprivileged user used at runtime. This
# materializes and executes the packaged platform binary. Exact semver builds
# additionally assert the version; dist-tags such as the default `latest`
# cannot be compared literally and only require a valid version response.
RUN VERSION_OUTPUT="$(su tingly -c "tingly-box version")" \
    && printf '%s\n' "$VERSION_OUTPUT" \
    && INSTALLED_VERSION="$(printf '%s\n' "$VERSION_OUTPUT" | awk '$1 == "Version:" { print $2 }')" \
    && test -n "$INSTALLED_VERSION" \
    && case "${TINGLY_VERSION#v}" in \
         [0-9]*.[0-9]*.[0-9]*) test "$INSTALLED_VERSION" = "v${TINGLY_VERSION#v}" ;; \
         *) true ;; \
       esac

# This small entrypoint remains necessary for bind mounts. Docker creates a
# new host bind mount with the host user's ownership; it must be made writable
# before the process drops to the unprivileged tingly user.
COPY build/docker/docker-entrypoint-npm.sh /usr/local/bin/docker-entrypoint.sh
RUN chmod +x /usr/local/bin/docker-entrypoint.sh
ENTRYPOINT ["/usr/local/bin/docker-entrypoint.sh"]

EXPOSE 12580
VOLUME ["/app/.tingly-box"]

# Probe the running server over HTTP rather than spawning a second
# `tingly-box` process. A CLI process opens the same SQLite database as the
# server (WAL mode, plus every store's AutoMigrate), and a second writer on a
# Docker Desktop bind mount corrupted a user's usage_records table (#1912).
# The unauthenticated /api/v1/info/health route is what the server itself
# answers; node is already in the image, node:*-slim has no curl/wget.
HEALTHCHECK --interval=30s --timeout=10s --start-period=20s --retries=3 \
    CMD ["node", "-e", "fetch('http://127.0.0.1:'+(process.env.TINGLY_PORT||12580)+'/api/v1/info/health').then(r=>process.exit(r.ok?0:1),()=>process.exit(1))"]

# PM2 supervises the actual foreground server instead of starting a second
# `pm2 logs` process. `--` separates PM2 flags from Tingly Box arguments.
CMD ["sh", "-c", "DEBUG_ARGS=''; [ \"${TINGLY_DEBUG}\" = 'true' ] && DEBUG_ARGS='--verbose --debug'; exec pm2-runtime start /usr/local/bin/tingly-box --name tingly-box -- start --no-daemon --host \"${TINGLY_HOST}\" --port \"${TINGLY_PORT}\" ${DEBUG_ARGS}"]
