FROM alpine AS data
RUN mkdir /data

FROM gcr.io/distroless/static:nonroot
LABEL org.opencontainers.image.source="https://github.com/gabe565/trmnl-nightscout"
COPY trmnl-nightscout /
COPY --from=data --chown=nonroot:nonroot /data /data
ENV DATA_DIR=/data
ENTRYPOINT ["/trmnl-nightscout"]
