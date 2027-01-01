# Real programs of others to test against. Not a part of GeekTerm.
FROM debian:trixie-slim AS server
RUN apt-get update && apt-get install -y --no-install-recommends openssh-server lrzsz ckermit gkermit procps tftp-hpa atftp curl netbase iputils-ping traceroute iperf3 iproute2 && rm -rf /var/lib/apt/lists/* && mkdir -p /run/sshd
COPY sshd_legacy /etc/ssh/sshd_legacy
COPY start.sh way.sh /
CMD ["sh", "/start.sh", "server"]

FROM debian:trixie-slim AS small
RUN apt-get update && apt-get install -y --no-install-recommends dropbear-bin openssh-sftp-server lrzsz gkermit procps login inetutils-telnetd inetutils-inetd netbase stunnel4 openssl && rm -rf /var/lib/apt/lists/*
COPY start.sh /start.sh
CMD ["sh", "/start.sh", "small"]
