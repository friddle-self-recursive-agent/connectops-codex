FROM node:22-bookworm-slim
ARG CODEX_VERSION=0.177.1
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates git \
    && rm -rf /var/lib/apt/lists/* \
    && npm install --global "@openai/codex@${CODEX_VERSION}" \
    && npm cache clean --force
WORKDIR /workspace
