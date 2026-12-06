FROM golang:1.26-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY cmd/ ./cmd/
COPY internal/ ./internal/
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=tmpfs,target=/tmp \
    CGO_ENABLED=0 GOCACHE=/tmp/go-cache go build -mod=readonly -trimpath \
    -ldflags="-s -w" -o /out/pennyos-api ./cmd/api

FROM scratch
LABEL org.opencontainers.image.source="https://github.com/Penny-Labs/pennyos-api"
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/pennyos-api /pennyos-api

USER 65532:65532
ENV PENNYOS_HTTP_ADDR=0.0.0.0:8080
EXPOSE 8080
ENTRYPOINT ["/pennyos-api"]
CMD ["serve"]
