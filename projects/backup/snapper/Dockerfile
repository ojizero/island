# Keep the Go version the same as in mise.toml and go.mod.
FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go test ./... \
	&& CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /snapper .

# One static binary and nothing else: no shell, no btrfs tools.
FROM scratch
COPY --from=build /snapper /snapper
ENTRYPOINT ["/snapper"]
