FROM docker.m.daocloud.io/library/golang:1.22-alpine AS build
WORKDIR /src
ENV GOPROXY=https://goproxy.cn,direct
RUN apk add --no-cache ca-certificates
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/pianmu ./cmd/pianmu

FROM docker.m.daocloud.io/library/alpine:3.20
RUN apk add --no-cache ca-certificates tzdata
WORKDIR /app
COPY --from=build /out/pianmu /usr/local/bin/pianmu
ENV PIANMU_DATA=/data
ENV PIANMU_ADDR=:8787
ENV TZ=Asia/Shanghai
VOLUME ["/data"]
EXPOSE 8787
CMD ["pianmu"]
