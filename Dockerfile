# syntax=docker/dockerfile:1.7
FROM --platform=$BUILDPLATFORM golang:1.27 AS builder
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src

# Copy go module manifests first for efficient caching
COPY go.mod go.sum ./
RUN go mod download

# Copy the rest of the source
COPY . .

# Build for target platform
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -o /src/bin/partite-server ./cmd/server
RUN mkdir -p /var/lib/partite

# Distroless runtime stage
FROM --platform=$TARGETPLATFORM gcr.io/distroless/static-debian12 AS runtime
# Copy the pre-built binary from builder stage
COPY --from=builder /src/bin/partite-server /partite-server
COPY --from=builder --chown=nonroot:nonroot /var/lib/partite /var/lib/partite

USER nonroot:nonroot
VOLUME [ "/var/lib/partite" ]
ENV DB_URL=file:/var/lib/partite/partite.db
ENV MCP_QUEUE_DB_URL=file:/var/lib/partite/mcp_queue.db
ENV CREDENTIALS_DB_URL=file:/var/lib/partite/credentials.db
CMD ["/partite-server"]
