set -e
mountpoint -q /srv/nas || mount -t tmpfs tmpfs /srv/nas   # overlayfs cannot be exported over NFS
mkdir -p /srv/nas/smb /srv/nas/nfs && chown anna /srv/nas/smb && chmod 777 /srv/nas/nfs
cat > /etc/samba/smb.conf <<C
[global]
server role = standalone server
map to guest = never
[backup]
path = /srv/nas/smb
read only = no
valid users = anna
[filme]
path = /srv/nas/smb
C
printf 'geheim, mit = Sonderzeichen\ngeheim, mit = Sonderzeichen\n' | smbpasswd -a -s anna
echo '/srv/nas/nfs *(rw,sync,no_subtree_check,no_root_squash,fsid=77,insecure)' > /etc/exports
mount -t nfsd nfsd /proc/fs/nfsd 2>/dev/null || true
rpcbind; exportfs -ra; rpc.nfsd 4; rpc.mountd
exec smbd --foreground --no-process-group
