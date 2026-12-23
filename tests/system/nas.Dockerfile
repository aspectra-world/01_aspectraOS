# A NAS for the tests: SMB (user anna) and NFS on the same folder.
FROM debian:trixie-slim
RUN apt-get update -q && DEBIAN_FRONTEND=noninteractive apt-get install -y -q --no-install-recommends samba nfs-kernel-server rpcbind \
 && rm -rf /var/lib/apt/lists/* && useradd -M anna && mkdir -p /srv/nas
COPY nas.sh /nas.sh
CMD ["bash", "/nas.sh"]
