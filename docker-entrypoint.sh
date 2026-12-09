#!/bin/sh
set -eu

if [ "${1:-sync}" = "sync" ]; then
    shift || true
    STORE="${LINKDING_WISHLIST_STORE:-/data/wishlist.db}"
    OUT_DIR="${LINKDING_WISHLIST_OUT:-/out}"
    CDP="${CDP_URL:-${LINKDING_WISHLIST_CDP_URL:-}}"

    if [ -n "$CDP" ] && [ "${SYNC_AMAZON:-true}" = "true" ]; then
        /usr/local/bin/linkding-wishlist-ssg sync-amazon \
            --cdp-url "$CDP" \
            --max-pages "${AMAZON_MAX_PAGES:-3}"
    fi

    /usr/local/bin/linkding-wishlist-ssg scrape \
        --store "$STORE" \
        --timebox "${WISHLIST_TIMEBOX:-15m}" \
        --careful-cap "${WISHLIST_CAREFUL_CAP:-3}" \
        --normal-cap "${WISHLIST_NORMAL_CAP:-50}"

    exec /usr/local/bin/linkding-wishlist-ssg build \
        --store "$STORE" \
        --cache-thumbs \
        --out "$OUT_DIR" "$@"
fi

exec /usr/local/bin/linkding-wishlist-ssg "$@"
