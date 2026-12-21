# The baseline arm's shell (#818): grep, git and one language server, no product.
# baseline.sh builds a target, prepares it with a network and then takes the network away.
FROM golang:1.26.12-bookworm@sha256:d82c8c8dab5c865232fec0667bc1d1e7796800739ec1cac0c9ba88dd744adeb0 AS go
RUN apt-get update && apt-get install -y --no-install-recommends ripgrep jq && rm -rf /var/lib/apt/lists/*
RUN GOBIN=/usr/local/libexec go install golang.org/x/tools/gopls@v0.20.0 && rm -rf /root/.cache /go/pkg
RUN git config --system safe.directory '*'
# One warm server for every session: a cold gopls would reload three repositories per question.
COPY gopls-client.sh /usr/local/bin/gopls
ENV GOWORK=/opt/go.work GOFLAGS=-mod=readonly GOTOOLCHAIN=local
WORKDIR /corpus

FROM eclipse-temurin:25-jre@sha256:daac5882d913911e9e6a8636545b89fa774963a97a2f18f57825d288246ff15a AS jre25

FROM eclipse-temurin:21-jdk@sha256:a23dfdaf46f0fed2a5332565fe504fc02cfe0149ca68f6a58722ab96020cf68d AS java
RUN apt-get update && apt-get install -y --no-install-recommends git python3 ripgrep jq curl && rm -rf /var/lib/apt/lists/*
COPY --from=jre25 /opt/java/openjdk /opt/jre25
ARG JDTLS=jdt-language-server-1.64.0-202612071418.tar.gz
RUN mkdir /opt/jdtls && curl -fsSL "https://download.eclipse.org/jdtls/milestones/1.64.0/$JDTLS" -o /tmp/j.tgz \
 && sha256sum /tmp/j.tgz | tee /opt/jdtls.sha256 | grep -q '^3621cbc4.*5debdf6fd ' && tar -xzf /tmp/j.tgz -C /opt/jdtls && rm /tmp/j.tgz
RUN git config --system safe.directory '*'
COPY jdtls-client.sh /usr/local/bin/jdtls
COPY jdtls-query.py /opt/jdtls-query.py
ENV JDTLS_JAVA=/opt/jre25/bin/java
WORKDIR /corpus
