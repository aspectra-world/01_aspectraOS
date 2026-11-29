# Tiny test image for update/rollback tests. BROKEN=1 builds an image that exits immediately.
FROM nginx:stable-alpine
ARG VERSION=1
ARG BROKEN=0
RUN echo "testweb version ${VERSION}" > /usr/share/nginx/html/index.html \
 && if [ "$BROKEN" = "1" ]; then printf '#!/bin/sh\necho broken build >&2\nexit 1\n' > /docker-entrypoint.sh && chmod +x /docker-entrypoint.sh; fi
