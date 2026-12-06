FROM golang:1.27-bookworm AS build

WORKDIR /src
COPY deploy/images/slot/main.go .
RUN go mod init slot && CGO_ENABLED=0 go build -o /out/slot .

FROM debian:bookworm-slim

COPY --from=build /out/slot /usr/local/bin/slot
USER 65534
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/slot"]
