FROM golang:alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /linkding-wishlist-ssg ./cmd/linkding-wishlist-ssg

FROM alpine:3.21

RUN apk add --no-cache ca-certificates && mkdir -p /data /out
COPY --from=builder /linkding-wishlist-ssg /usr/local/bin/linkding-wishlist-ssg
COPY docker-entrypoint.sh /usr/local/bin/docker-entrypoint.sh
RUN chmod +x /usr/local/bin/docker-entrypoint.sh

WORKDIR /data
ENV LINKDING_WISHLIST_STORE=/data/wishlist.db \
    LINKDING_WISHLIST_OUT=/out \
    LINKDING_WISHLIST_CACHE_THUMBS=true \
    SYNC_AMAZON=true \
    AMAZON_MAX_PAGES=3 \
    WISHLIST_TIMEBOX=15m \
    WISHLIST_CAREFUL_CAP=3 \
    WISHLIST_NORMAL_CAP=50

ENTRYPOINT ["/usr/local/bin/docker-entrypoint.sh"]
CMD ["sync"]
