FROM --platform=$BUILDPLATFORM golang:1.26-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY Makefile ./
COPY cmd/ cmd/
COPY docs/images/ docs/images/
COPY internal/ internal/
RUN --mount=type=cache,target=/root/.cache/go-build make node-binaries

FROM alpine:3.23
RUN apk add --no-cache ca-certificates openssh-client tzdata \
    && adduser -D -u 10001 -h /data goroce \
    && chmod 0700 /data
WORKDIR /opt/goroce
COPY LICENSE ./
COPY --from=build /src/node-binaries/ node-binaries/
ENV PATH="/opt/goroce:${PATH}" HOME=/data GOROCE_TOKEN_FILE=/data/admin.token
ARG TARGETARCH
RUN ln -s node-binaries/goroce-linux-${TARGETARCH} goroce \
    && goroce version

USER goroce
VOLUME ["/data"]
EXPOSE 8080
ENTRYPOINT ["goroce"]
CMD ["serve", "-discover", "-http-all", "-db", "/data/goroce.db", "-node-bin-dir", "./node-binaries"]
