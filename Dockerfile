# syntax=docker/dockerfile:1
FROM golang:1.23 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/rollout-guard ./cmd

FROM gcr.io/distroless/static:nonroot
COPY --from=build /out/rollout-guard /rollout-guard
USER 65532:65532
ENTRYPOINT ["/rollout-guard"]
