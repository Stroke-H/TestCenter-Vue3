FROM mitmproxy/mitmproxy:12.3.1@sha256:2711066c855659b5af8b1dbb84494ed3eff69b42ece439c60b4fe09a2db829d4
USER root
RUN mkdir -p /capture/conf /capture/resources /opt/testcenter && chown -R 10001:10001 /capture
COPY bridge.py debugging.py expert.py native_view.py /opt/testcenter/
USER 10001:10001
WORKDIR /capture
ENV HOME=/tmp PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1
ENTRYPOINT ["mitmweb"]
