# Cortex dashboard — multi-stage build producing a minimal standalone image.
FROM node:22-alpine AS build
WORKDIR /src

COPY package.json package-lock.json* ./
RUN npm install

COPY . .
RUN npm run build

FROM node:22-alpine
WORKDIR /app
RUN addgroup -S cortex && adduser -S cortex -G cortex

COPY --from=build /src/.next/standalone ./
COPY --from=build /src/.next/static ./.next/static

USER cortex
EXPOSE 3742
ENV PORT=3742
ENV HOSTNAME=0.0.0.0
ENTRYPOINT ["node", "server.js"]
