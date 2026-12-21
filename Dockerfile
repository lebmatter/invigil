# Builds the single Invigil binary and ships it in a slim Debian image with
# WeasyPrint, which renders certificates as PDF files for their emails.
#
#   docker build --build-arg VERSION=$(git describe --tags --always) -t invigil .
#
# Pin both base images by digest from your approved registry before using
# this for a release build.

FROM golang:1.26-bookworm AS build
WORKDIR /src

# Module downloads are cached separately from the source. If modules must
# come through a private proxy, pass its address as a build secret or from
# the builder's environment, never as a build argument with a token in it.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
ARG VERSION=dev
RUN make build VERSION="${VERSION}" \
    && mkdir -p /out/data/uploads \
    && cp invigil /out/invigil

FROM debian:trixie-slim
# Root certificates for outgoing TLS (SMTP, storage bucket, OIDC, payments),
# time zone data for TZ, and WeasyPrint with fonts for certificate PDFs
# (Liberation stands in for Times New Roman, Arial and Courier New). The font
# cache is built here, so the renderer writes nothing at run time.
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        ca-certificates tzdata weasyprint fonts-liberation fonts-dejavu-core \
    && fc-cache -f \
    && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/invigil /invigil
# Uploaded images live here when uploads.provider is "filesystem": mount a
# volume on /data.
COPY --from=build --chown=65534:65534 /out/data /data

# Runs as an unprivileged user. Inside the container the server listens on
# every interface; publish the port only to the reverse proxy that
# terminates TLS, not to the internet.
USER 65534:65534
ENV INVIGIL_APP__ADDRESS=0.0.0.0:9000 \
    INVIGIL_UPLOADS__PATH=/data/uploads \
    INVIGIL_CERTIFICATES__PDF_COMMAND="weasyprint - -" \
    HOME=/tmp \
    XDG_CACHE_HOME=/tmp/.cache
EXPOSE 9000
VOLUME ["/data"]

# Configuration comes from INVIGIL_* environment variables, and from the
# file below if one is mounted (it is optional).
ENTRYPOINT ["/invigil"]
CMD ["--config", "/etc/invigil/config.toml"]
