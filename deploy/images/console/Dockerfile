FROM golang:1.27-bookworm AS build

WORKDIR /src
COPY . .
RUN cd console && CGO_ENABLED=0 go build -trimpath -o /out/console ./cmd/console

FROM debian:bookworm-slim

RUN apt-get update \
	&& apt-get install -y --no-install-recommends wget \
	&& rm -rf /var/lib/apt/lists/*
COPY --from=build /out/console /usr/local/bin/console
USER 65534:65534
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/console"]
