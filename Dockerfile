FROM golang:1.22-bookworm AS build

WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/m-saude-api ./cmd/api

FROM debian:bookworm-slim AS tesseract-runtime

RUN apt-get update \
    && apt-get install -y --no-install-recommends tesseract-ocr tesseract-ocr-eng \
    && rm -rf /var/lib/apt/lists/*

RUN set -eux; \
    mkdir -p /distroless-root/usr/bin \
        /distroless-root/usr/share/tesseract-ocr \
        /distroless-root/var/lib/m-saude; \
    cp /usr/bin/tesseract /distroless-root/usr/bin/tesseract; \
    cp -a /usr/share/tesseract-ocr/. /distroless-root/usr/share/tesseract-ocr/; \
    ldd /usr/bin/tesseract \
        | awk '/=> \// { print $3 } /^\// { print $1 }' \
        | sort -u \
        | while read -r lib; do \
            mkdir -p "/distroless-root$(dirname "$lib")"; \
            cp -L "$lib" "/distroless-root$lib"; \
        done; \
    mkdir -p /distroless-root/lib64; \
    cp -L /lib64/ld-linux-x86-64.so.2 /distroless-root/lib64/ld-linux-x86-64.so.2; \
    chown -R 65532:65532 /distroless-root/var/lib/m-saude

FROM gcr.io/distroless/base-debian12:nonroot

COPY --from=tesseract-runtime /distroless-root/ /
COPY --from=build /out/m-saude-api /usr/local/bin/m-saude-api

ENV TESSDATA_PREFIX=/usr/share/tesseract-ocr/5/tessdata
ENV PATH=/usr/local/bin:/usr/bin:/bin
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/m-saude-api"]
