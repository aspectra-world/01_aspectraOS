#!/bin/bash
# Builds self-update test releases for the QEMU test (tests/qemu/out/fx/):
#   NEXT1  good, signed            → must install
#   NEXT2  broken binary, signed   → must roll back
#   NEXT3  signed with a wrong key → must be rejected before anything changes
# Usage: tests/qemu/make-fixtures.sh <iso-version>   (needs keys + .secrets/update.key)
set -euo pipefail
cd "$(dirname "$0")/../.."
BASE=${1:?iso version}
IFS=. read -r MA MI PA <<<"$BASE"
N1="$MA.$MI.$((PA+1))"; N2="$MA.$MI.$((PA+2))"; N3="$MA.$MI.$((PA+3))"
PUB=$(cat keys/update.pub)
rm -rf tests/qemu/out/fx && mkdir -p tests/qemu/out/fx
docker run --rm -v "$PWD:/repo" -v aspectra-gocache:/go -w /repo/backend golang:1-trixie sh -euc "
  FX=/repo/tests/qemu/out/fx; R='go run ./cmd/aspectra-release'
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags \"-s -w -X main.Version=$N1 -X aspectra.local/aspectrad/internal/selfupdate.PublicKey=$PUB\" -o \$FX/aspectrad-$N1 ./cmd/aspectrad
  mkdir -p \$FX/$N1 \$FX/$N2 \$FX/$N3
  \$R pack --version $N1 --bin \$FX/aspectrad-$N1 --catalog /repo/catalog --out \$FX/$N1/aspectraos-update-amd64.tar.gz
  \$R sign /repo/.secrets/update.key \$FX/$N1/aspectraos-update-amd64.tar.gz
  printf '#!/bin/sh\n[ \"\$1\" = version ] && { echo $N2; exit 0; }\necho broken >&2; exit 1\n' > \$FX/broken
  \$R pack --version $N2 --bin \$FX/broken --catalog /repo/catalog --out \$FX/$N2/aspectraos-update-amd64.tar.gz
  \$R sign /repo/.secrets/update.key \$FX/$N2/aspectraos-update-amd64.tar.gz
  \$R pack --version $N3 --bin \$FX/aspectrad-$N1 --catalog /repo/catalog --out \$FX/$N3/aspectraos-update-amd64.tar.gz
  \$R keygen \$FX/evil.key \$FX/evil.pub >/dev/null
  \$R sign \$FX/evil.key \$FX/$N3/aspectraos-update-amd64.tar.gz
  rm -f \$FX/aspectrad-$N1 \$FX/broken \$FX/evil.*
"
printf '%s %s %s\n' "$N1" "$N2" "$N3" > tests/qemu/out/fx/versions
echo "fixtures: $N1 (good) $N2 (broken) $N3 (bad signature)"
