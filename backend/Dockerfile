# Two images from one build: --target backend and --target agent.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY deploy deploy
COPY internal internal
ARG TARGETOS TARGETARCH VERSION=dev IMAGES=local
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
    -ldflags "-s -w -X myvm/internal/buildinfo.Version=$VERSION -X myvm/internal/buildinfo.Images=$IMAGES" \
    -o /out/ ./cmd/myvm ./cmd/agent && mkdir /out/data

FROM gcr.io/distroless/static-debian13:nonroot AS agent
COPY --from=build /out/agent /usr/local/bin/agent
COPY --from=build --chown=65532:65532 /out/data /var/lib/myvm
USER 65532:65532
ENTRYPOINT ["agent"]
CMD ["run"]

FROM gcr.io/distroless/static-debian13:nonroot AS backend
COPY --from=build /out/myvm /usr/local/bin/myvm
USER 65532:65532
EXPOSE 8080 8081
ENTRYPOINT ["myvm"]
CMD ["serve"]
