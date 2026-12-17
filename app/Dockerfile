# syntax=docker/dockerfile:1.29

# Build stage for the web UI
FROM node:22-alpine AS frontend-builder

WORKDIR /app/web

COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./

# Pin pnpm: `pnpm@latest` changes build-script behavior between majors.
RUN npm install -g pnpm@11.5.1 && pnpm install --frozen-lockfile

COPY web/ .
RUN pnpm run build

# Build stage
FROM golang:1.27-alpine AS builder

WORKDIR /app
RUN apk add --no-cache git

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG VERSION=dev
ARG GIT_COMMIT=unknown
ARG BUILD_TIME=unknown
RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags "-s -w -X 'github.com/mqtt-home/miele-to-mqtt-gw/version.Version=${VERSION}' -X 'github.com/mqtt-home/miele-to-mqtt-gw/version.GitCommit=${GIT_COMMIT}' -X 'github.com/mqtt-home/miele-to-mqtt-gw/version.BuildTime=${BUILD_TIME}'" \
    -trimpath -o miele2mqtt .

# Final stage
FROM gcr.io/distroless/static:nonroot

WORKDIR /
COPY --from=builder /app/miele2mqtt /miele2mqtt
COPY --from=frontend-builder /app/web/dist /web/dist
USER nonroot:nonroot

ENTRYPOINT ["/miele2mqtt", "/var/lib/miele-to-mqtt-gw/config.json"]
