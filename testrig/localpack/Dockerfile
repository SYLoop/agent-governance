# Harness rig for the local pack: real Claude Code and OpenCode binaries,
# a non-root user, no model key. The agov binary is mounted at /opt/agov.
FROM node:22
ARG CLAUDE_CODE_VERSION=2.1.347
ARG OPENCODE_VERSION=1.19.6
RUN npm install -g --silent @anthropic-ai/claude-code@${CLAUDE_CODE_VERSION} opencode-ai@${OPENCODE_VERSION} \
 && apt-get update -qq && apt-get install -y -qq --no-install-recommends procps git sqlite3 >/dev/null \
 && rm -rf /var/lib/apt/lists/* \
 && useradd -m -s /bin/bash dev
USER dev
WORKDIR /home/dev
