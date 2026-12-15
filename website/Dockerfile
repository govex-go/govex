FROM golang:1.24-alpine AS builder

WORKDIR /src
COPY . .

RUN go build -o /usr/local/bin/govex ./cmd/govex \
 && govex build website --client-js -o /out/govex-website

FROM alpine:3.21
RUN apk add --no-cache ca-certificates
COPY --from=builder /out/govex-website /usr/local/bin/govex-website

ENV PORT=3000
EXPOSE 3000
ENTRYPOINT ["/usr/local/bin/govex-website"]
