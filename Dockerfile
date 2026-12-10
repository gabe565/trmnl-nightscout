#syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS build
WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG TARGETOS
ARG TARGETARCH
RUN --mount=type=cache,target=/root/.cache \
  CGO_ENABLED=0 GOOS="$TARGETOS" GOARCH="$TARGETARCH" \
  go build -ldflags='-w -s' -trimpath

RUN mkdir /data


FROM gcr.io/distroless/static:nonroot
COPY --from=build /app/trmnl-nightscout /
COPY --from=build --chown=nonroot:nonroot /data /data
ENV DATA_DIR=/data
ENTRYPOINT ["/trmnl-nightscout"]
