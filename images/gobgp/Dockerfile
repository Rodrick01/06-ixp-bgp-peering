# GoBGP from an upstream release, on Alpine. The lab runs it as the route
# server and as the GoBGP router.
FROM alpine:3.24.4

# The release to package. SHA256SUMS holds the checksums published with that
# release, so the two change together.
ARG GOBGP_VERSION=4.12.0

# Set by BuildKit to the architecture of the image being built.
ARG TARGETARCH

COPY SHA256SUMS /tmp/SHA256SUMS

# iproute2 replaces the BusyBox "ip" with the full command, which has JSON
# output. The archive is checked against SHA256SUMS before it is unpacked.
RUN set -eux; \
    apk add --no-cache iproute2; \
    cd /tmp; \
    archive="gobgp_${GOBGP_VERSION}_linux_${TARGETARCH}.tar.gz"; \
    wget -q "https://github.com/osrg/gobgp/releases/download/v${GOBGP_VERSION}/${archive}"; \
    grep " ${archive}\$" SHA256SUMS > expected; \
    sha256sum -c expected; \
    tar -xzf "${archive}" -C /usr/local/bin gobgp gobgpd; \
    rm "${archive}" expected SHA256SUMS; \
    gobgpd --version
