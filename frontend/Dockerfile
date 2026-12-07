# syntax=docker/dockerfile:1
ARG BUN_BUILD_IMAGE=dhi.io/bun:1.4.5-alpine3.23-dev@sha256:6ef3f818c7c7daca3ceda662417afbb26de861258876e1b11eda0a65bc8edb21
ARG BUN_RUNTIME_IMAGE=dhi.io/bun:1.4.5-alpine3.23@sha256:409441b93a6cdd52fe64b552cf0386f57935a298648973c3f94e9e5836b98612

FROM ${BUN_BUILD_IMAGE} AS build
USER 0:0
ENV NEXT_TELEMETRY_DISABLED=1
WORKDIR /app/frontend
COPY frontend/package.json frontend/bun.lock ./
RUN --mount=type=cache,target=/root/.bun/install/cache,id=project-creator-bun-1.4.5 bun install --frozen-lockfile
COPY contracts /app/contracts
COPY graph /app/graph
COPY frontend /app/frontend
ARG PROJECT_CREATOR_BASE_PATH=""
ARG PROJECT_CREATOR_BFF_CSRF=""
RUN bun run codegen && bun run build

FROM ${BUN_RUNTIME_IMAGE} AS runtime
ENV NODE_ENV=production NEXT_TELEMETRY_DISABLED=1 HOSTNAME=0.0.0.0 PORT=3000
WORKDIR /app
COPY --from=build --chown=65532:65532 /app/frontend/.next/standalone ./
COPY --from=build --chown=65532:65532 /app/frontend/.next/static ./frontend/.next/static
COPY --from=build --chown=65532:65532 /app/frontend/public ./frontend/public
USER 65532:65532
EXPOSE 3000
ENTRYPOINT []
CMD ["bun", "frontend/server.js"]
