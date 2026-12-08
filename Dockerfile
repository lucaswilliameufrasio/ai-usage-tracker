# syntax=docker/dockerfile:1.7
# Servidor (tracker) do ai-usage-tracker. O agente NÃO usa esta imagem: ele roda
# na máquina da pessoa, dentro do serviço de usuário.

FROM node:26-bookworm-slim AS web
WORKDIR /src/web
RUN npm install --global pnpm@12.16.1
COPY web/package.json web/pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY web ./
RUN pnpm build

FROM golang:1.27.4-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/tracker ./cmd/tracker

FROM debian:bookworm-slim
RUN apt-get update \
	&& apt-get install -y --no-install-recommends ca-certificates curl \
	&& rm -rf /var/lib/apt/lists/* \
	&& groupadd --gid 10001 tracker \
	&& useradd --uid 10001 --gid tracker --home-dir /data --shell /usr/sbin/nologin tracker \
	&& install -d -o tracker -g tracker -m 700 /data \
	&& install -d -o root -g root -m 755 /app/web
COPY --from=build /out/tracker /usr/local/bin/tracker
COPY --from=web /src/web/dist /app/web
USER 10001:10001
ENV TRACKER_ADDR=0.0.0.0:8787 \
	TRACKER_DATA_DIR=/data \
	TRACKER_WEB_DIR=/app/web
EXPOSE 8787
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
	CMD ["curl", "-fsS", "http://127.0.0.1:8787/healthz"]
ENTRYPOINT ["/usr/local/bin/tracker"]
