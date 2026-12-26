# syntax=docker/dockerfile:1.7
#
# The engine that keeps the copies of the data, in an image of its own: only who wants them
# needs it. DuckDB is C++, so it is built for each architecture on a machine that has it.
#
#   docker build -t mad-lake:latest lake

# DuckDB needs glibc: with the one of Alpine it is several times slower.
FROM golang:1.27-trixie AS build

WORKDIR /build

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . ./
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=1 go build -trimpath -ldflags "-s -w" -o /out/mad-lake . \
 && CGO_ENABLED=1 go test -c -o /out/ ./engine ./keeper \
 && go run ./extensions /out/duckdb \
 && mkdir -p /out/writable/data /out/writable/var/tmp && mkdir -m 700 /out/writable/data/lake /out/writable/var/tmp/lake

# --------------------------------------------------------------- the image
FROM gcr.io/distroless/cc-debian13 AS engine

COPY --from=build /out/mad-lake /usr/bin/mad-lake
# Inside the image, so that nothing is ever downloaded.
COPY --from=build /out/duckdb /opt/duckdb
# A new volume takes its owner from here.
COPY --from=build --chown=10001:10001 /out/writable/data/ /data/
COPY --from=build --chown=10001:10001 /out/writable/var/tmp/lake/ /var/tmp/lake/
USER 10001:10001
ENTRYPOINT ["mad-lake"]
CMD ["serve"]

# ------------------------------------------- the same image, with its tests
FROM engine AS test

COPY --from=build /out/engine.test /out/keeper.test /usr/bin/
ENV MD_LAKE_EXTENSIONS=/opt/duckdb MD_LAKE_COMMAND=/usr/bin/mad-lake
ENTRYPOINT []
CMD ["engine.test"]

FROM engine
