FROM alpine:3.22
RUN apk add --no-cache ca-certificates
COPY --chmod=755 bin/spire-race-server /app/spire-race-server
USER 65532:65532
ENTRYPOINT ["/app/spire-race-server"]
