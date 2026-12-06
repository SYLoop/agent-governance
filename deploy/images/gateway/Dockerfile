FROM golang:1.27-bookworm AS build

WORKDIR /src
COPY . .
RUN cd services/gateway && CGO_ENABLED=0 go build -trimpath -o /out/gateway ./cmd/gateway

FROM debian:bookworm-slim

RUN apt-get update \
	&& apt-get install -y --no-install-recommends util-linux \
	&& rm -rf /var/lib/apt/lists/* \
	&& useradd --system --uid 65532 --home /var/lib/agent-governance --create-home --shell /usr/sbin/nologin gateway
COPY --from=build /out/gateway /usr/local/bin/gateway
COPY deploy/images/gateway/entrypoint.sh /entrypoint.sh
RUN chmod 755 /entrypoint.sh
EXPOSE 8443
ENTRYPOINT ["/entrypoint.sh"]
