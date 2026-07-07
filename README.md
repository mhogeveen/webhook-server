# webhook-server

A small HTTP server that accepts a JSON webhook describing a todo and appends it,
in [todo.txt](https://github.com/todotxt/todo.txt) format, to a file on disk. After
each successful write it commits the change and pushes it to the file's git remote
(see [Git sync](#git-sync)).

## Endpoints

### `POST /webhook/todo`

Appends a todo to the configured file. Requires a `Authorization: Bearer <token>`
header matching `AUTH_TOKEN`.

Request body:

```json
{
  "priority": "A",
  "creationDate": "2026-06-24",
  "description": "Write the webhook docs",
  "contexts": ["home", "computer"],
  "projects": ["webhook-server"],
  "kvs": { "due": "2026-06-30" }
}
```

| Field          | Required | Rules                                  |
| -------------- | -------- | -------------------------------------- |
| `description`  | yes      | non-empty                              |
| `priority`     | no       | single uppercase letter                |
| `creationDate` | no       | `YYYY-MM-DD`                           |
| `contexts`     | no       | list of non-empty strings (`@` prefix) |
| `projects`     | no       | list of non-empty strings (`+` prefix) |
| `kvs`          | no       | map of non-empty values (`key:value`)  |

Unknown fields are rejected. The example above is written as:

```
(A) 2026-06-24 Write the webhook docs @home @computer +webhook-server due:2026-06-30
```

Responses: `201 Created` on success, `400` for an invalid body, `401` for a bad
token, `405` for a non-POST method, `500` on a write or git failure.

The request body is capped at 1 MiB. Each request is assigned an `X-Request-ID`
(honoured from the incoming header if present, otherwise generated) and echoed
back in the response.

## Git sync

On every successful todo write the server runs the following in `TODO_PATH`:

```
git checkout main
git add .
git commit -m "[Automated] To-do creation at <timestamp>"
git push
```

Any git step failing returns `500`. This means the deployment environment must:

- have `git` on `PATH`,
- have `TODO_PATH` be a git working tree with a `main` branch and a configured remote,
- have a committer identity (`user.name` / `user.email`),
- be able to authenticate the push (SSH key or HTTPS credential helper).

## Configuration

Set via environment variables (see `.env.example`):

| Variable     | Required | Default          | Description                                        |
| ------------ | -------- | ---------------- | -------------------------------------------------- |
| `AUTH_TOKEN` | yes      | —                | Bearer token for the webhook                       |
| `PORT`       | no       | `8080`           | Listen port                                        |
| `TODO_PATH`  | no       | `~/git/todo`     | Git working tree; todos are appended to `inbox.txt` inside it |

## Development

```sh
cp .env.example .env   # then fill in AUTH_TOKEN
go run .               # or: air   (live reload, see .air.toml)
go test ./...
```

`rest.http` contains ready-to-run example requests.

## Docker

The repo ships a multi-stage `Dockerfile` and a `docker-compose.yml`.

- **Build stage** — `golang:1.26-alpine` compiles a static binary
  (`CGO_ENABLED=0`, stripped with `-ldflags="-s -w"`).
- **Runtime stage** — `alpine:3.20` with `git`, `ca-certificates`, and
  `openssh-client` installed (required because the handler shells out to `git`;
  a `scratch`/distroless image will *not* work). Runs as an unprivileged user
  `app` with UID/GID `1000:1000`.

### Build and run directly

```sh
docker build -t webhook-server .

docker run --rm -p 8080:8080 \
  -e AUTH_TOKEN=your-secret-token \
  -e TODO_PATH=/data/todo \
  -v /path/to/your/todo-repo:/data/todo \
  -v "$HOME/.gitconfig:/home/app/.gitconfig:ro" \
  -v "$HOME/.ssh:/home/app/.ssh:ro" \
  webhook-server
```

### Docker Compose

Put configuration in a `.env` file next to `docker-compose.yml` (it is gitignored):

```sh
AUTH_TOKEN=your-secret-token
TODO_REPO=/absolute/path/to/your/todo-repo   # mounted at /data/todo (default: ./todo)
PORT=8080                                     # host port (container always uses 8080)
# APP_UID=1000                                # override the runtime UID if needed
# APP_GID=1000                                # override the runtime GID if needed
```

Then:

```sh
docker compose up --build -d      # build + run in the background
docker compose logs -f            # follow logs
docker compose down               # stop
```

Compose mounts:

| Host                | Container              | Purpose                                   |
| ------------------- | ---------------------- | ----------------------------------------- |
| `$TODO_REPO`        | `/data/todo`           | The git repo todos are written and pushed |
| `$HOME/.gitconfig`  | `/home/app/.gitconfig` | Committer identity (read-only)            |
| `$HOME/.ssh`        | `/home/app/.ssh`       | SSH keys for pushing (read-only)          |

Compose sets `user: "1000:1000"` (override with `APP_UID` / `APP_GID`).

### Permissions & deployment notes

This image is intended to run in an LXC operating as UID/GID `1000:1000`; the
runtime user is fixed to match so the mounted repo and credentials line up.

- The mounted repo, `.ssh`, and `.gitconfig` must be readable/writable by
  `1000:1000`.
- If git reports **"dubious ownership"** for the repo, add it as a safe
  directory in the mounted `.gitconfig`:
  ```sh
  git config --global --add safe.directory /data/todo
  ```
- **HTTPS remotes**: drop the `.ssh` mount and instead provide a credential
  helper or token via the mounted `.gitconfig`.
- **SSH remotes**: the first push may fail on host-key verification if
  `known_hosts` is empty — either mount a populated `known_hosts` or add
  `StrictHostKeyChecking accept-new` to the mounted SSH config.
