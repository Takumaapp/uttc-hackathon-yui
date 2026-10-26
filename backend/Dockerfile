# 1 段目：Go でビルドする（go.mod の Go のバージョンとそろえる）
FROM golang:1.27 AS build
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /server .

# 2 段目：できあがった 1 ファイルだけを、シェルもない最小のイメージに入れる（小さく、攻撃されにくい）
FROM gcr.io/distroless/static-debian12
COPY --from=build /server /server
ENV PORT=8080
EXPOSE 8080
CMD ["/server"]
