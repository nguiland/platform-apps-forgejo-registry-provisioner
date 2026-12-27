FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine3.25 AS builder

ARG TARGETOS
ARG TARGETARCH

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG SOURCE_DATE_EPOCH

RUN CGO_ENABLED=0 \
    GOOS=${TARGETOS:-linux} \
    GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o manager ./cmd && \
    if [ -n "${SOURCE_DATE_EPOCH:-}" ]; then touch -d "@${SOURCE_DATE_EPOCH}" manager; fi && \
    rm -rf /root/.cache/go-build

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5

WORKDIR /
COPY --from=builder /src/manager /manager
ENTRYPOINT ["/manager"]
