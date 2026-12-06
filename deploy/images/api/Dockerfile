FROM golang:1.27-bookworm AS build

WORKDIR /src
COPY . .
RUN cd services/api && CGO_ENABLED=0 go build -trimpath -o /out/controlplane ./cmd/controlplane

FROM debian:bookworm-slim

COPY --from=build /out/controlplane /usr/local/bin/controlplane
USER 65534:65534
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/controlplane"]
