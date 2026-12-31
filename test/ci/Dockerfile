# The jobs "check" and "linux" of build.yml on any computer. See docs/CI-CD.md.
FROM golang:1.27.5@sha256:3e9fdd830830e9c6005d172aefd8a14aa1fd193c9975c6cb244b7810173f6d1a
RUN apt-get update && apt-get install -y --no-install-recommends \
	libgtk-4-dev libwebkitgtk-6.0-dev iputils-ping traceroute openssh-client openssh-server zip jq nodejs pipx shellcheck \
	&& rm -rf /var/lib/apt/lists/*
RUN useradd -m tester && mkdir -p /work /cache && chown tester /work /cache
USER tester
ENV GOPATH=/cache/go GOCACHE=/cache/build PIPX_HOME=/cache/pipx
WORKDIR /work
