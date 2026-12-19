# syntax=mirror.gcr.io/docker/dockerfile:1.29

# Build stages run on the build platform and cross-compile, so multi-arch images need no emulation.
FROM --platform=$BUILDPLATFORM mirror.gcr.io/library/node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM mirror.gcr.io/library/golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
ARG VERSION=dev
ARG REVISION=
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION} -X main.revision=${REVISION}" -o /out/vitrine ./cmd/vitrine \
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
