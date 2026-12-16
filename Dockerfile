FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/collections ./cmd/collections

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /out/collections /usr/local/bin/collections
COPY LICENSE THIRD_PARTY_NOTICES.md /usr/share/licenses/collections/
COPY licenses/ /usr/share/licenses/collections/licenses/
USER 10001:10001
ENV SERVICE_PORT=8080
EXPOSE 8080
HEALTHCHECK --interval=15s --timeout=3s --start-period=10s CMD ["/usr/local/bin/collections", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/collections"]
