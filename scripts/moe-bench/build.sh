#!/usr/bin/env bash
#
# Builds llama-server for the rig's card in an image of its own, for the MoE
# bench workflow (#1138): toskar-moe-NAME, from a repository at a ref.
#
#   scripts/moe-bench/build.sh NAME REPOSITORY REF [DATE]
#
# With DATE, the ref's last commit before it: a version that was fast once,
# when a newer one isn't. BASE is ROCm's image.
set -euo pipefail

docker build -t "toskar-moe-$1" --build-arg REPO="$2" --build-arg REF="$3" --build-arg BEFORE="${4:-}" \
  --build-arg BASE="${BASE:?}" -f - . <<'DOCKERFILE'
ARG BASE
FROM ${BASE}
ARG REPO
ARG REF
ARG BEFORE
RUN apt-get update && apt-get install -y --no-install-recommends cmake git curl && rm -rf /var/lib/apt/lists/*
RUN git clone --filter=blob:none "$REPO" /src && cd /src && git checkout "$REF" && \
    if [ -n "$BEFORE" ]; then git checkout "$(git rev-list -1 --before="$BEFORE" HEAD)"; fi && \
    cmake -B build -DGGML_HIP=ON -DAMDGPU_TARGETS=gfx1100 -DCMAKE_BUILD_TYPE=Release \
      -DCMAKE_C_COMPILER=/opt/rocm/bin/amdclang -DCMAKE_CXX_COMPILER=/opt/rocm/bin/amdclang++ && \
    cmake --build build -j"$(nproc)" --target llama-server
DOCKERFILE
echo "toskar-moe-$1 is at $(docker run --rm "toskar-moe-$1" git -C /src log -1 --format='%h, %cs')." | tee -a "${GITHUB_STEP_SUMMARY:-/dev/null}"
