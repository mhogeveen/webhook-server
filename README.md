# webhook-server

A small HTTP server that accepts a JSON webhook describing a todo and appends it,
in [todo.txt](https://github.com/todotxt/todo.txt) format, to a file on disk.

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
token, `405` for a non-POST method, `500` on a write failure.

## Configuration

Set via environment variables (see `.env.example`):

| Variable     | Required | Default                 | Description                          |
| ------------ | -------- | ----------------------- | ------------------------------------ |
| `AUTH_TOKEN` | yes      | —                       | Bearer token for the webhook         |
| `PORT`       | no       | `8080`                  | Listen port                          |
| `TODO_FILE`  | no       | `~/git/todo/inbox.txt`  | File todos are appended to           |

## Development

```sh
cp .env.example .env   # then fill in AUTH_TOKEN
go run .               # or: air   (live reload, see .air.toml)
go test ./...
```

`rest.http` contains ready-to-run example requests.
