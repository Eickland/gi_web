FROM golang:1.27-alpine AS build

WORKDIR /src
COPY go.mod ./
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/giweb .

FROM alpine:3.21

RUN apk add --no-cache tzdata ca-certificates \
    && adduser -D -H -u 10001 giweb \
    && mkdir -p /var/lib/giweb \
    && chown giweb:giweb /var/lib/giweb

ENV TZ=Europe/Moscow
WORKDIR /srv

COPY --from=build /out/giweb /usr/local/bin/giweb

USER giweb
EXPOSE 8080

ENTRYPOINT ["giweb"]
CMD ["-addr", ":8080", "-config", "/srv/content.json", "-content", "/srv/content"]
