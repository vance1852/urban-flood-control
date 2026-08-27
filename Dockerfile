FROM golang:1.22-bookworm

WORKDIR /app

COPY go.mod go.sum ./
RUN GOTOOLCHAIN=local go mod download

COPY . .
RUN GOTOOLCHAIN=local go build -trimpath -ldflags='-s -w' -o /out/urban-flood-control ./cmd/server

ENV FLOOD_HTTP_ADDR=:8080 \
    FLOOD_DB_PATH=/var/lib/urban-flood-control/flood-control.db \
    FLOOD_BOOTSTRAP_ADMIN=commander

RUN mkdir -p /var/lib/urban-flood-control
EXPOSE 8080
HEALTHCHECK --interval=5s --timeout=3s --start-period=5s --retries=12 CMD wget -qO- http://127.0.0.1:8080/healthz || exit 1

ENTRYPOINT ["/out/urban-flood-control"]
