FROM golang:1.27-bookworm AS dev
RUN apt-get update && apt-get install -y --no-install-recommends \
    gcc-mingw-w64-x86-64 libgl1-mesa-dev xorg-dev libwayland-dev libxkbcommon-dev \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
CMD ["go", "test", "./..."]

FROM dev AS build
ARG VERSION=dev
ARG REPOSITORY=karyeet/ytdlp-gui
RUN --mount=type=cache,target=/root/.cache/go-build \
    go test -cover -trimpath -vet=all -mod=readonly ./... && \
    flags="-s -w -X main.version=$VERSION -X main.repository=$REPOSITORY" && \
    mkdir /out && \
    CGO_ENABLED=1 GOOS=windows GOARCH=amd64 CC=x86_64-w64-mingw32-gcc \
        go build -trimpath -ldflags "$flags -H=windowsgui" -o /out/ytdlp-gui-windows-amd64.exe . && \
    go build -trimpath -ldflags "$flags" -o /tmp/ytdlp-gui . && \
    tar -C /tmp -czf /out/ytdlp-gui-linux-$(go env GOARCH).tar.gz ytdlp-gui

FROM scratch AS artifacts
COPY --from=build /out/ /
