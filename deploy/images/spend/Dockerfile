FROM golang:1.27-bookworm AS build

WORKDIR /src
COPY . .
RUN cd services/spend && CGO_ENABLED=0 go build -trimpath -o /out/spend ./cmd/spend

FROM debian:bookworm-slim

COPY --from=build /out/spend /usr/local/bin/spend
COPY services/spend/pricing.example.json /etc/agent-governance/pricing.json
ENV SPEND_PRICING_FILE=/etc/agent-governance/pricing.json
ENV SPEND_HTTP_ADDR=:8080
USER 65534:65534
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/spend"]
