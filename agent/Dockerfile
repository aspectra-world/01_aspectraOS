# aspectra-agent image. Build context: backend/  (make agent)
FROM --platform=$BUILDPLATFORM golang:1-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
ARG TARGETOS=linux
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.Version=${VERSION}" -o /aspectra-agent ./cmd/aspectra-agent

FROM scratch
LABEL org.opencontainers.image.source=https://github.com/aspectra-world/01_aspectraOS \
      org.opencontainers.image.description="aspectra-agent: bindet einen Docker-Host in aspectraOS ein"
COPY --from=build /aspectra-agent /usr/local/bin/aspectra-agent
ENV PATH=/usr/local/bin
VOLUME /data
EXPOSE 7443
ENTRYPOINT ["/usr/local/bin/aspectra-agent"]
