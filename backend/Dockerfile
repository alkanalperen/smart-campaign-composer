FROM golang:1.27 AS base
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .

# Used by `make test`.
FROM base AS test
CMD ["sh", "-c", "go vet ./... && go test -race -count=1 ./..."]

FROM base AS build
RUN CGO_ENABLED=0 go build -o /out/ ./cmd/...

# One image holds all backend commands; docker-compose.yml picks which one runs.
FROM alpine:3.24 AS runtime
COPY --from=build /out/ /usr/local/bin/
USER nobody
