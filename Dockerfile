# syntax=docker/dockerfile:1
# Build:  docker build -t agentsboard .
# Run:    docker run -p 127.0.0.1:8080:8080 -v kanban-data:/data agentsboard
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/agentsboard ./cmd/server

FROM alpine:3.22
RUN adduser -D -u 10001 app \
 && mkdir -p /data \
 && chown app:app /data
COPY --from=build /out/agentsboard /usr/local/bin/agentsboard
USER app
ENV KANBAN_DB=/data/kanban.db
EXPOSE 8080
VOLUME /data
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s \
  CMD wget -qO /dev/null http://127.0.0.1:8080/ || exit 1
ENTRYPOINT ["agentsboard"]
CMD ["--addr", "0.0.0.0:8080"]