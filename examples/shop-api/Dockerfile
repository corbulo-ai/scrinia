FROM golang:1.25 AS build
WORKDIR /src
COPY . .
RUN go build -o /shop-api .

FROM gcr.io/distroless/base
COPY --from=build /shop-api /shop-api
ENTRYPOINT ["/shop-api"]
