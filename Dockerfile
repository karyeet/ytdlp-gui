FROM golang:1.27-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS toolchain
RUN apt-get update && apt-get install -y --no-install-recommends \
    gcc-mingw-w64-x86-64 libgl1-mesa-dev xorg-dev libwayland-dev libxkbcommon-dev \
    xz-utils zip unzip pkg-config python3 \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /src

# Optional desktop test. Stream the exact CI archive over stdin with no
# network, host display, Docker socket, or host filesystem mounted.
FROM toolchain AS desktop-test
RUN apt-get update && apt-get install -y --no-install-recommends \
    xvfb xauth xdotool libgl1-mesa-dri && rm -rf /var/lib/apt/lists/*
COPY scripts/test-desktop.py scripts/
USER 65534:65534
CMD ["xvfb-run", "-a", "-s", "-screen 0 1280x800x24 -dpi 96", "python3", "scripts/test-desktop.py", "-"]

FROM toolchain AS dev
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY *.go ./
COPY internal/ internal/
COPY cmd/cleanup/ cmd/cleanup/
COPY cmd/winicon/ cmd/winicon/
CMD ["go", "test", "./..."]

# Keep native media builds independent of GUI, Go module and installer changes.
FROM toolchain AS sources
COPY internal/tools/signature.go internal/tools/release_asset_test.go internal/tools/
COPY scripts/fetch.sh scripts/media.sh scripts/
RUN bash scripts/fetch.sh sources /sources && \
    mkdir /out && cp scripts/media.sh scripts/fetch.sh /sources/ && \
    tar -czf /out/ytdlp-gui-tool-sources.tar.gz -C /sources \
      ffmpeg-9.1.tar.xz lame_3.100.orig.tar.gz yt-dlp.tar.gz media.sh fetch.sh

FROM sources AS linux
RUN bash scripts/media.sh linux-amd64 /sources /linux && \
    bash scripts/fetch.sh linux-amd64 /linux

FROM sources AS windows
RUN bash scripts/media.sh windows-amd64 /sources /windows && \
    bash scripts/fetch.sh windows-amd64 /windows

FROM dev AS build
RUN --mount=type=cache,target=/root/.cache/go-build \
    go test -cover -trimpath -vet=all -mod=readonly ./...
COPY scripts/package.sh scripts/NOTICE.txt scripts/
ARG VERSION=dev
ARG REPOSITORY=karyeet/ytdlp-gui

FROM build AS package-linux
COPY --from=linux /linux /linux
RUN --mount=type=cache,target=/root/.cache/go-build \
    bash scripts/package.sh linux-amd64 /linux /out
COPY scripts/build-linux-installer.sh scripts/install-linux.sh scripts/uninstall-linux.sh scripts/
RUN --network=none bash scripts/build-linux-installer.sh /out

FROM package-linux AS test-linux-installer
COPY scripts/test-linux-installer.sh scripts/
RUN --network=none setpriv --reuid=65534 --regid=65534 --clear-groups bash scripts/test-linux-installer.sh /out

FROM build AS package-windows
# Both shortcuts use the target executable's first icon. Generate it only
# in this build stage so the portable EXE and MSI contain the same resource.
RUN --mount=type=cache,target=/root/.cache/go-build \
    go run -mod=readonly ./cmd/winicon < internal/desktop/icon.svg > /tmp/download.ico && \
    echo '1 ICON "/tmp/download.ico"' | x86_64-w64-mingw32-windres -J rc -O coff -o icon_windows_amd64.syso
COPY --from=windows /windows /windows
RUN --mount=type=cache,target=/root/.cache/go-build \
    bash scripts/package.sh windows-amd64 /windows /out

FROM scratch AS linux-artifacts
COPY --from=package-linux /out/ytdlp-gui-linux-amd64.tar.gz /
COPY --from=test-linux-installer /out/ytdlp-gui-linux-amd64.run /
COPY --from=sources /out/ytdlp-gui-tool-sources.tar.gz /

FROM scratch AS windows-artifacts
COPY --from=package-windows /out/ytdlp-gui-windows-amd64.zip /

# Local builds export the same individual files in a single directory.
FROM scratch AS artifacts
COPY --from=linux-artifacts / /
COPY --from=windows-artifacts / /
