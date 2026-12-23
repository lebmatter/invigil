# Builds the single Invigil binary and ships it in an empty image, with
# Typst (one static binary) to draw certificates.
#
#   docker build --build-arg VERSION=$(git describe --tags --always) -t invigil .
#
# Pin the base image by digest from your approved registry before using this
# for a release build. Typst is pinned by version and SHA-256 in
# dev/fetch-typst.sh.

FROM golang:1.26-bookworm AS build
WORKDIR /src

# Typst first: it changes less often than the source. Its release is an
# .xz archive.
COPY dev/fetch-typst.sh dev/fetch-typst.sh
RUN apt-get update \
    && apt-get install -y --no-install-recommends xz-utils \
    && rm -rf /var/lib/apt/lists/* \
    && sh dev/fetch-typst.sh /out/usr/local/bin

# Module downloads are cached separately from the source. If modules must
# come through a private proxy, pass its address as a build secret or from
# the builder's environment, never as a build argument with a token in it.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
ARG VERSION=dev
# /tmp is where each certificate is drawn, in a folder of its own.
RUN make build VERSION="${VERSION}" \
    && mkdir -p /out/data/uploads /out/tmp \
    && chmod 1777 /out/tmp \
    && touch /out/tmp/.keep \
    && cp invigil /out/invigil

FROM scratch
# Root certificates for outgoing TLS (SMTP, storage bucket, OIDC, payments)
# and time zone data for TZ.
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /usr/share/zoneinfo /usr/share/zoneinfo
COPY --from=build /out/usr/local/bin/typst /usr/local/bin/typst
# Owned by the app's user: COPY does not keep /tmp's sticky, world-writable
# mode everywhere, and some builders make an empty folder anew (hence .keep).
COPY --from=build --chown=65534:65534 /out/tmp /tmp
COPY --from=build /out/invigil /invigil
# Uploaded images (uploads.provider "filesystem") and proctoring recordings
# (storage.provider "filesystem", the default) live here: mount a volume on
# /data.
COPY --from=build --chown=65534:65534 /out/data /data

# Runs as an unprivileged user. Inside the container the server listens on
# every interface; publish the port only to the reverse proxy that
# terminates TLS, not to the internet.
USER 65534:65534
ENV INVIGIL_APP__ADDRESS=0.0.0.0:9000 \
    INVIGIL_UPLOADS__PATH=/data/uploads \
    INVIGIL_STORAGE__PATH=/data/recordings \
    INVIGIL_CERTIFICATES__TYPST=/usr/local/bin/typst \
    TMPDIR=/tmp
EXPOSE 9000
VOLUME ["/data"]

# Configuration comes from INVIGIL_* environment variables, and from the
# file below if one is mounted (it is optional).
ENTRYPOINT ["/invigil"]
CMD ["--config", "/etc/invigil/config.toml"]
