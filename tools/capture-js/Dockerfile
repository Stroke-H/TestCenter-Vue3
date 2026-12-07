FROM scratch
COPY runner /runner
COPY --chown=10001:10001 licenses /licenses
USER 10001:10001
ENTRYPOINT ["/runner"]
