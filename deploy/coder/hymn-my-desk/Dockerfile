FROM node:22-bookworm-slim

ARG INSTALL_AI_CLIS=false
ARG INSTALL_CHROMIUM=false

RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates \
    curl \
    git \
    jq \
    openssh-client \
    ripgrep \
    tini \
    util-linux \
    && if [ "$INSTALL_CHROMIUM" = "true" ]; then \
         apt-get install -y --no-install-recommends chromium; \
       fi \
    && rm -rf /var/lib/apt/lists/*

RUN if [ "$INSTALL_AI_CLIS" = "true" ]; then \
      npm install -g @anthropic-ai/claude-code @openai/codex; \
    fi

# Recreate non-root UID 1000 user cleanly regardless of base image's `node` user.
RUN set -eux; \
    if id -u node >/dev/null 2>&1; then \
      usermod -l coder -d /home/coder -m node; \
      groupmod -n coder node; \
    else \
      groupadd -g 1000 coder && useradd -m -u 1000 -g coder -s /bin/bash coder; \
    fi; \
    mkdir -p /home/coder/workspace /var/lib/hymn/byos-credentials/claude /var/lib/hymn/byos-credentials/codex /var/lib/hymn/byos-credentials/run; \
    rm -rf /var/run/hymn && ln -s /var/lib/hymn/byos-credentials/run /var/run/hymn; \
    chown -R coder:coder /home/coder /var/lib/hymn

COPY hymn-desk-init.sh /usr/local/bin/hymn-desk-init.sh
COPY hymn-oauth-lock /usr/local/bin/hymn-oauth-lock
RUN chmod 0755 /usr/local/bin/hymn-desk-init.sh /usr/local/bin/hymn-oauth-lock

USER coder
WORKDIR /home/coder/workspace
ENV HOME=/home/coder
ENV T3_PORT=3773

ENTRYPOINT ["/usr/bin/tini", "--"]
CMD ["/usr/local/bin/hymn-desk-init.sh"]
