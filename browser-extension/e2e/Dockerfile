ARG GO_VERSION=1.27.5
ARG BUN_VERSION=1.4.5

FROM fyneio/fyne-cross-images:v1.3.2-linux AS paw-build

ARG GO_VERSION
ENV GOTOOLCHAIN=go${GO_VERSION}

WORKDIR /workspace

COPY go.mod go.sum ./
RUN --mount=type=cache,id=paw-e2e-mod,target=/go/pkg/mod \
    go mod download

COPY main.go ./
COPY FyneApp.toml ./
COPY logo/paw.png ./logo/paw.png
COPY cmd/seed/main.go ./cmd/seed/main.go
COPY internal/ ./internal/

# Reuse dependencies and compiled Fyne packages when Paw sources change.
RUN --mount=type=cache,id=paw-e2e-mod,target=/go/pkg/mod \
    --mount=type=cache,id=paw-e2e-go,target=/root/.cache/go-build \
    --mount=type=cache,id=paw-e2e-zig,target=/root/.cache/zig \
    mkdir -p /out \
    && flags="-isystem /usr/include -L/usr/lib/$(uname -m)-linux-gnu" \
    && CC="zig cc ${flags}" CXX="zig c++ ${flags}" \
        fyne build --tags migrated_fynedo -o /out/paw \
    && go build -o /out/paw-seed ./cmd/seed

FROM oven/bun:${BUN_VERSION} AS extension-build

WORKDIR /workspace/browser-extension

COPY browser-extension/ ./
RUN bun install --frozen-lockfile \
    && bun run build \
    && bun run build:firefox

RUN bun run typecheck

FROM mcr.microsoft.com/playwright:v1.66.0-resolute AS runtime

ENV HOME=/home/paw \
    PAW_HOME=/home/paw/.paw-e2e \
    DISPLAY=:99

RUN apt-get update \
    && apt-get install -y --no-install-recommends xdotool \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --create-home --shell /bin/bash paw \
    && mkdir -p /artifacts /tmp/.X11-unix /home/paw/.cache \
    && chmod 1777 /tmp/.X11-unix \
    && chown paw:paw /artifacts /home/paw/.cache

COPY --from=paw-build --chown=paw:paw /out/paw /usr/local/bin/paw
COPY --from=paw-build --chown=paw:paw /out/paw-seed /usr/local/bin/paw-seed
COPY --from=extension-build --chown=paw:paw /workspace/browser-extension/.output/chrome-mv3/ /workspace/browser-extension/.output/chrome-mv3/
# Autofill runs the Firefox-generated injection without loading the Firefox extension.
COPY --from=extension-build --chown=paw:paw /workspace/browser-extension/.output/firefox-mv3/background.js /workspace/browser-extension/.output/firefox-mv3/
COPY --from=extension-build --chown=paw:paw /workspace/browser-extension/node_modules/@playwright/ /workspace/browser-extension/node_modules/@playwright/
COPY --from=extension-build --chown=paw:paw /workspace/browser-extension/node_modules/playwright/ /workspace/browser-extension/node_modules/playwright/
COPY --from=extension-build --chown=paw:paw /workspace/browser-extension/node_modules/playwright-core/ /workspace/browser-extension/node_modules/playwright-core/
COPY --from=extension-build --chown=paw:paw /workspace/browser-extension/package.json /workspace/browser-extension/
COPY --from=extension-build --chown=paw:paw /workspace/browser-extension/playwright.config.ts /workspace/browser-extension/
COPY --from=extension-build --chown=paw:paw \
    /workspace/browser-extension/e2e/authorization.spec.ts \
    /workspace/browser-extension/e2e/autofill.spec.ts \
    /workspace/browser-extension/e2e/desktop.ts \
    /workspace/browser-extension/e2e/login.html \
    /workspace/browser-extension/e2e/entrypoint.sh \
    /workspace/browser-extension/e2e/
COPY --from=extension-build --chown=paw:paw /workspace/browser-extension/utils/test-helpers/fake-port.ts /workspace/browser-extension/utils/test-helpers/

USER paw
WORKDIR /workspace/browser-extension

ENTRYPOINT ["bash", "/workspace/browser-extension/e2e/entrypoint.sh"]
