FROM debian:12
WORKDIR /app
COPY bin/market-demo /app/market-demo
COPY certs/hi-lan-ca.crt /app/hi-lan-ca.crt
EXPOSE 19580
USER 1000:1000
ENTRYPOINT ["/app/market-demo","-config","/run/demo/config.json"]
