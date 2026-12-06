# syntax=docker/dockerfile:1
# Build from the repository root:
#   docker build -f examples/crud/Dockerfile -t tenon-crud .
# tenon build --image (v0.6) will produce the same image without Docker.

FROM golang:1.27 AS build
WORKDIR /src
# The example is its own module, which uses the repository's packages and
# starters (replace directives): copy the whole repository.
COPY . .
WORKDIR /src/examples/crud
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/crud .

FROM scratch
COPY --from=build /out/crud /crud
# Non-root, no shell, no package manager.
USER 65532:65532
ENV TENON_PROFILE=prod
# 8080: application. 9090: management (/livez, /readyz, /openapi.json),
# never publish it. TENON_MIGRATE=up runs the migrations and exits.
EXPOSE 8080 9090
ENTRYPOINT ["/crud"]
