# syntax=docker/dockerfile:1
FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY *.go ./
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /nozomi . \
 && mkdir -p /out/data

FROM scratch
# TLS roots for HTTPS to the feed and to Teams.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /nozomi /nozomi
COPY --from=build --chown=65532:65532 /out/data /data
USER 65532:65532
VOLUME /data
ENV FEED_URL=https://radar.cloudflare.com/zero-wire/rss \
    STATE_FILE=/data/state.json \
    POLL_INTERVAL=10m
ENTRYPOINT ["/nozomi"]
