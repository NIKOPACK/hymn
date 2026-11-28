# syntax=docker/dockerfile:1

FROM node:22-alpine AS web-builder
WORKDIR /repo
RUN corepack enable
COPY package.json pnpm-workspace.yaml pnpm-lock.yaml ./
COPY apps/web/package.json ./apps/web/
RUN pnpm install --frozen-lockfile
COPY contracts ./contracts
COPY apps/web ./apps/web
COPY apps/server/internal/webui ./apps/server/internal/webui
RUN pnpm --filter @hymn/web build

FROM golang:1.26-alpine AS server-builder
WORKDIR /repo/apps/server
COPY apps/server/go.mod apps/server/go.sum ./
RUN go mod download
COPY apps/server ./
COPY --from=web-builder /repo/apps/server/internal/webui/dist ./internal/webui/dist
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/hymn ./cmd/hymn

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=server-builder /out/hymn /usr/local/bin/hymn
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/hymn"]
