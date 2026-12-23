FROM debian:bookworm-slim

RUN apt-get update && apt-get install -y --no-install-recommends \
      ca-certificates \
      curl \
      ethtool \
      iproute2 \
      iputils-ping \
      pciutils \
      smartmontools \
      traceroute \
      tzdata \
      usbutils \
    && rm -rf /var/lib/apt/lists/*

ENV TZ=Asia/Shanghai

ENTRYPOINT ["/bin/sh", "-c", "exec /usr/local/bin/homelab-agent -listen \"${HOMELAB_LISTEN:-127.0.0.1:4180}\" -static /app/dist -data /vol1/1000/Docker/HomeLabOS -docker-sock /var/run/docker.sock -mihomo-url http://127.0.0.1:9090"]
