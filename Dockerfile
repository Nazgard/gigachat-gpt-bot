FROM golang:1.22-alpine AS build

WORKDIR /src/
COPY . /src/
RUN apk update && apk add --no-cache git ca-certificates tzdata curl
RUN curl -sSL https://gu-st.ru/content/Other/doc/russiantrustedca.pem -o /usr/local/share/ca-certificates/russiantrustedca.pem && \
    cat /usr/local/share/ca-certificates/russiantrustedca.pem >> /etc/ssl/certs/ca-certificates.crt
RUN update-ca-certificates
RUN CGO_ENABLED=0 go build -o /bin/app .

FROM scratch
COPY --from=build /bin/app /bin/app
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /usr/share/zoneinfo /usr/share/zoneinfo
ENV TZ=Europe/Moscow
WORKDIR /bin/
ENTRYPOINT ["/bin/app"]