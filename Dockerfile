FROM golang:1.22-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/account-book-api ./cmd/api


FROM alpine:3.20
RUN apk add --no-cache ca-certificates
WORKDIR /app
COPY --from=build /out/account-book-api /app/account-book-api
EXPOSE 8013
ENTRYPOINT ["/app/account-book-api"]
