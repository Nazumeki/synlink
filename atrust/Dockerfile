FROM hagb/docker-atrust@sha256:978d613b9d863a80ebaf9ea3e9cf75f2c8dfc39cadd28cac41f865a1a0eed5ca

# Run campus SSO in the same network namespace as the aTrust callback.
RUN sed -i 's/ftp.cn.debian.org/deb.debian.org/g' /etc/apt/sources.list \
    && apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends firefox-esr \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --create-home browser

COPY --chmod=755 xdg-open /usr/bin/xdg-open
