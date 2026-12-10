# BUILDER STATEMENTS
#
# These will be deleted at the end.
#
FROM golang:1.27.4-alpine AS builder

COPY . /opt/mcp-postgres
WORKDIR /opt/mcp-postgres

ENV LANG=en_US.UTF-8
ENV LANGUAGE=en_US:en
ENV LC_ALL=en_US.UTF-8

RUN apk add --no-cache --virtual webstuff \
      ca-certificates curl git \
    && go mod download -x \
    && go mod vendor \
    && apk del webstuff

RUN GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -mod=vendor -ldflags '-s -w' -o /usr/local/bin/app cmd/main.go

#
# ACTUAL IMAGE
#
FROM alpine:3.24.3

RUN apk --no-cache add ca-certificates

# Amazon RDS CA bundle, added to the system trust store so sslmode=verify-full works without
# sslrootcert. Also kept as a file for an explicit sslrootcert=/etc/ssl/rds/eu-west-1-bundle.pem.
ADD --chmod=644 https://truststore.pki.rds.amazonaws.com/eu-west-1/eu-west-1-bundle.pem /etc/ssl/rds/eu-west-1-bundle.pem
RUN cp /etc/ssl/rds/eu-west-1-bundle.pem /usr/local/share/ca-certificates/rds-eu-west-1-bundle.crt \
    && update-ca-certificates

COPY --from=builder /usr/local/bin/app /usr/local/bin/app
# The config is not baked in: mount it at /mcp-config.yaml (see docs/configuration.md).

EXPOSE 8080

USER 10100:10100

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -q -O /dev/null http://localhost:8080/actuator/health/liveness || exit 1

CMD ["/usr/local/bin/app", "-c", "/mcp-config.yaml"]
