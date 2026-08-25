FROM golang:1.22-alpine AS build
WORKDIR /src
COPY . .
RUN go build -trimpath -ldflags='-s -w' -o /out/ipamd ./cmd/ipamd
FROM alpine:3.20
RUN adduser -D -u 10001 app
COPY --from=build /out/ipamd /usr/local/bin/ipamd
USER app
EXPOSE 8092
ENTRYPOINT ["/usr/local/bin/ipamd"]
