FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /notify-me .

FROM alpine:3.20
RUN apk add --no-cache ca-certificates
COPY --from=build /notify-me /usr/local/bin/notify-me
USER nobody
ENTRYPOINT ["notify-me"]
