# pgxmql

[![CI](https://github.com/pgx-contrib/pgxmql/actions/workflows/ci.yml/badge.svg)](https://github.com/pgx-contrib/pgxmql/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/pgx-contrib/pgxmql?include_prereleases)](https://github.com/pgx-contrib/pgxmql/releases)
[![Go Reference](https://pkg.go.dev/badge/github.com/pgx-contrib/pgxmql.svg)](https://pkg.go.dev/github.com/pgx-contrib/pgxmql)
[![License](https://img.shields.io/github/license/pgx-contrib/pgxmql)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![pgx](https://img.shields.io/badge/pgx-v5-blue)](https://github.com/jackc/pgx)
[![hashicorp/mql](https://img.shields.io/badge/hashicorp%2Fmql-enabled-blueviolet)](https://github.com/hashicorp/mql)

A [pgx](https://github.com/jackc/pgx) adapter for
[hashicorp/mql](https://github.com/hashicorp/mql) dynamic filtering, layered on
top of [pgxquery](https://github.com/pgx-contrib/pgxquery). Transpile MQL
expressions into parameterized PostgreSQL `WHERE` fragments with `Where`, or
splice them into SQL `/* AND query.where */` sentinels with `NewQueryRewriter`
or `NewWhereClause`.

## Installation

```bash
go get github.com/pgx-contrib/pgxmql
```

## Usage

### Transpiling to a SQL fragment

```go
type User struct {
    ID   int    `db:"id"`
    Name string `db:"name"`
    Role string `db:"role"`
}

where, args, err := pgxmql.Where(
    "role = 'admin'",
    pgxmql.WithModel(User{}),
)
```

### Rewriting a pgx query with `pgxquery` sentinels

```go
rw, err := pgxmql.NewQueryRewriter(
    "role = 'admin'",
    pgxmql.WithModel(User{}),
)
if err != nil {
    return err
}

rows, err := pool.Query(ctx,
    `SELECT id, name, role
       FROM users
      WHERE tenant_id = $1
        /* AND query.where */`,
    rw,
    42,
)
```

For fluent composition, use `NewWhereClause`, `In`, `And`, and `Or`. When the
condition is empty, the `/* AND query.where */` sentinel is dropped cleanly.

## Development

### DevContainer

Open in VS Code with the Dev Containers extension. The environment provides Go,
PostgreSQL 18, and Nix automatically.

```
PGX_DATABASE_URL=postgres://vscode@postgres:5432/pgxmql?sslmode=disable
```

### Nix

```bash
nix develop          # enter shell with Go
go tool ginkgo run -r
```

### Run tests

```bash
# Unit tests only (no database required)
go tool ginkgo run -r

# With integration tests
export PGX_DATABASE_URL="postgres://localhost/pgxmql?sslmode=disable"
go tool ginkgo run -r
```

## License

[MIT](LICENSE)
