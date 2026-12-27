FROM node:24.22.1-bookworm-slim AS web
WORKDIR /web
COPY web/package*.json ./
RUN --mount=type=cache,target=/root/.npm npm ci --no-audit --no-fund
COPY web ./
RUN npm run build

FROM golang:1.26-bookworm AS build
WORKDIR /src
COPY server/go.* ./
RUN go mod download
COPY server/ ./
COPY --from=web /web/dist/ ./static/
ENV CGO_ENABLED=0
RUN --mount=type=cache,target=/root/.cache/go-build go test ./... && go build -trimpath -ldflags="-s -w" -o /out/app/gentian .
RUN install -d -m 0700 -o 10001 -g 10001 /out/data

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/ /
WORKDIR /app
ENV DATA_DIR=/data
VOLUME ["/data"]
USER 10001:10001
EXPOSE 8080
ENTRYPOINT ["/app/gentian"]
