FROM docker.m.daocloud.io/library/alpine:3.20
RUN apk add --no-cache ca-certificates tzdata
COPY pianmu /usr/local/bin/pianmu
ENV PIANMU_DATA=/data
ENV PIANMU_ADDR=:8787
ENV TZ=Asia/Shanghai
VOLUME ["/data"]
EXPOSE 8787
CMD ["pianmu"]
