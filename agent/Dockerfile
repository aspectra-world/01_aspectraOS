# aspectra-agent image. Build context: backend/  (make agent)
FROM golang:1-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.Version=${VERSION}" -o /aspectra-agent ./cmd/aspectra-agent

FROM scratch
COPY --from=build /aspectra-agent /usr/local/bin/aspectra-agent
ENV PATH=/usr/local/bin
VOLUME /data
EXPOSE 7443
ENTRYPOINT ["/usr/local/bin/aspectra-agent"]
