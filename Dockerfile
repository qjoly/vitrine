# syntax=docker/dockerfile:1.29

FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json* ./
RUN if [ -f package-lock.json ]; then npm ci --no-audit --no-fund; else npm install --no-audit --no-fund; fi
COPY web/ ./
RUN npm run build

FROM golang:1.26 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/vitrine ./cmd/vitrine \
 && mkdir -p /out/data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/vitrine /vitrine
COPY --from=build --chown=65532:65532 /out/data /data
ENV VITRINE_LISTEN=:8080 \
    VITRINE_DATABASE_URL=sqlite:///data/vitrine.db
EXPOSE 8080
VOLUME /data
USER 65532:65532
ENTRYPOINT ["/vitrine", "serve"]
