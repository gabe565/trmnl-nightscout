FROM alpine AS data
RUN mkdir /data

FROM gcr.io/distroless/static:nonroot
ARG TARGETPLATFORM
COPY $TARGETPLATFORM/trmnl-nightscout /
COPY --from=data --chown=nonroot:nonroot /data /data
ENV DATA_DIR=/data
ENTRYPOINT ["/trmnl-nightscout"]
