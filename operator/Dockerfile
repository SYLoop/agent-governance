FROM golang:1.27.4-bookworm AS build
WORKDIR /src
COPY ops/rollout /src/ops/rollout
COPY operator /src/operator
WORKDIR /src/operator
ENV GOWORK=off
RUN go build -trimpath -o /out/agent-fleet-operator ./cmd/operator \
	&& go build -trimpath -o /out/agent-fleet-inventory ./cmd/inventory

FROM debian:bookworm-slim
RUN apt-get update \
	&& apt-get install -y --no-install-recommends ca-certificates \
	&& rm -rf /var/lib/apt/lists/*
COPY --from=build /out/agent-fleet-operator /usr/local/bin/agent-fleet-operator
COPY --from=build /out/agent-fleet-inventory /usr/local/bin/agent-fleet-inventory
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/agent-fleet-operator"]
