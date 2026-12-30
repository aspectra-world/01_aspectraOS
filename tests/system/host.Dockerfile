# A Docker host as people have it: an older Debian with systemd and Docker of its
# own. The base image is a dated one, so apt has real updates to install.
FROM debian:trixie-20250811-slim
RUN apt-get update -q && DEBIAN_FRONTEND=noninteractive apt-get install -y -q --no-install-recommends systemd systemd-sysv docker.io docker-cli ca-certificates iptables \
 && rm -rf /var/lib/apt/lists/* \
 && systemctl mask systemd-networkd-wait-online.service getty.target console-getty.service systemd-logind.service
VOLUME /var/lib/docker
STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]
