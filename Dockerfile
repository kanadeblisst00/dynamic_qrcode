FROM golang:1.27.2-alpine AS deps
ARG GOPROXY=https://goproxy.cn,direct
ENV GOPROXY=${GOPROXY}
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

FROM deps AS builder
COPY *.go schema.sql ./
COPY web ./web
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/ylb .

# CI runs the same PostgreSQL-backed Go regressions on each native architecture.
FROM deps AS test
RUN apk add --no-cache gcc musl-dev bash postgresql postgresql-client su-exec curl
COPY *.go schema.sql ./
COPY web ./web
COPY scripts/run_go_tests.sh ./scripts/run_go_tests.sh
ENTRYPOINT ["bash", "/src/scripts/run_go_tests.sh"]

FROM scratch AS runtime
WORKDIR /app
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=builder /out/ylb /usr/local/bin/ylb
ENV ADDR=0.0.0.0:8080
EXPOSE 8080
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/ylb"]
