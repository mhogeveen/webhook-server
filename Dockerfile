# syntax=docker/dockerfile:1

# ---- Build stage ----
FROM golang:1.26-alpine AS build

WORKDIR /src

# Cache module downloads separately from the source.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

# Build a static binary. CGO is off so it runs on Alpine without glibc.
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /out/webhook-server .

# ---- Runtime stage ----
FROM alpine:3.20

# git: the handler shells out to it. ca-certificates: HTTPS git remotes.
# openssh-client: only needed if you push over SSH remotes.
# User/group fixed to 1000:1000 to match the host (LXC) ownership of the
# mounted repo and SSH/git config, so file writes and pushes have permission.
RUN apk add --no-cache git ca-certificates openssh-client \
    && addgroup -g 1000 app \
    && adduser -D -u 1000 -G app app

COPY --from=build /out/webhook-server /usr/local/bin/webhook-server

USER app
EXPOSE 8080

ENTRYPOINT ["webhook-server"]
