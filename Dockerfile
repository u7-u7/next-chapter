ARG NODE_IMAGE=node:24-bookworm-slim

FROM ${NODE_IMAGE} AS base
WORKDIR /app
ENV NPM_CONFIG_USERCONFIG=/dev/null \
    NPM_CONFIG_REGISTRY=https://registry.npmjs.org

FROM base AS build
COPY package.json package-lock.json ./
RUN npm ci --include=dev --no-audit --no-fund
COPY server/ ./server/
COPY shared/ ./shared/
COPY browser-extension/profile.js browser-extension/profile.d.ts ./browser-extension/
COPY web/ ./web/
RUN npm run build

FROM base AS production-dependencies
COPY package.json package-lock.json ./
# tsx is a runtime dependency: npm start and the sync commands execute TS.
RUN npm ci --omit=dev --no-audit --no-fund \
    && npm cache clean --force

FROM base AS runtime
ENV NODE_ENV=production \
    HOST=0.0.0.0 \
    PORT=18100 \
    APP_ORIGIN=http://localhost:18100
LABEL org.opencontainers.image.title="Next Chapter" \
      org.opencontainers.image.description="Independent job assistant Web and API; external Career-compatible RAG and PostgreSQL are configured at runtime."
COPY --from=production-dependencies --chown=node:node /app/node_modules ./node_modules
COPY --from=build --chown=node:node /app/dist ./dist
COPY --from=build --chown=node:node /app/server ./server
COPY --from=build --chown=node:node /app/shared ./shared
COPY --chown=node:node package.json package-lock.json LICENSE THIRD_PARTY_NOTICES.md ./
COPY --chown=node:node scripts/migrate-opportunities.ts scripts/sync-opportunities.ts ./scripts/
# Create a fresh writable job-cache directory; never copy host runtime state.
RUN mkdir -p /app/.runtime && chown node:node /app/.runtime && chmod 700 /app/.runtime
USER node
EXPOSE 18100
HEALTHCHECK --interval=30s --timeout=5s --start-period=30s --retries=3 \
  CMD ["node", "-e", "fetch('http://127.0.0.1:'+(process.env.PORT||18100)+'/ready').then(async r=>{if(!r.ok||!(await r.json()).ready)process.exit(1)}).catch(()=>process.exit(1))"]
CMD ["node", "--import", "tsx", "server/src/index.ts"]
