# lease-lock：Kubernetes の Lease 1 つを「持ち主が 1 人だけの排他の権利」として取る・手放す・見張る道具と、
# Wake on LAN のマジックパケットを送る道具のイメージ。入れるのは道具だけ。使う側の名前空間・Lease の名前・
# 注記の接頭辞・MAC アドレスは、使う側が引数で渡す。
# 版はすべて固定する：作る段の基のイメージは digest（amd64 と arm64 を含む索引）、Go の部品は go.sum。
# 作る段は作る機械の上で動かし（BUILDPLATFORM）、Go の交差コンパイルで amd64 と arm64 の実行ファイルを作る。
FROM --platform=${BUILDPLATFORM} golang:1.27.5-trixie@sha256:9e90ede802d84ae4c908cea5ebd9751386bd5c925d94e51c45b38844341e4e50 AS build
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go test ./... \
 && CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/...

# 動かす段は何も入っていないイメージに実行ファイルだけを置く（シェルも無い）。root ではない利用者で動かす。
FROM scratch
COPY --from=build /out/lease-lock /out/wol /usr/local/bin/
USER 65532:65532
