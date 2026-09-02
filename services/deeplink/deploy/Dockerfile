FROM docker.m.daocloud.io/library/alpine:3.20
RUN apk add --no-cache ca-certificates tzdata
COPY deeplink /usr/local/bin/deeplink
RUN chmod +x /usr/local/bin/deeplink
ENV PIANMU_DB=/pianmu/pianmu.db
ENV PIANMU_DEEPLINK_DATA=/data
ENV PIANMU_DEEPLINK_ADDR=:8788
ENV PIANMU_DEEPLINK_SYNC=30m
ENV TZ=Asia/Shanghai
VOLUME ["/data"]
EXPOSE 8788
CMD ["deeplink", "serve"]
