# Configuration

| Variable | Default | Purpose |
|---|---|---|
| `POCKETFUSE_DB_PATH` | `./pocketfuse.db` | SQLite file path. In Compose use a path under `/data`. `:memory:` also works. |
| `POCKETFUSE_HOST` | `127.0.0.1` | Bind address. Use `0.0.0.0` in containers or for remote access. |
| `POCKETFUSE_PORT` | `7625` | HTTP port (`POCK` on a phone keypad). |
| `POCKETFUSE_DATA_DIR` | `./data` | Host directory bind-mounted to `/data` by Compose. |
| `POCKETFUSE_RETENTION_DAYS` | `7` | Delete traces, with their spans and scores, older than this many days. Runs at startup and hourly. `0` keeps everything. |

The Go process does not read `.env` itself — export variables in the shell:

```sh
POCKETFUSE_DB_PATH="$PWD/data/app.db" POCKETFUSE_PORT=4000 ./bin/pocketfuse
```

## Storage

A single SQLite file with upsert-by-ID semantics. Tables: `traces`,
`observations`, `sessions`, `scores`. Single-writer — sized for local
development, not high-throughput fleets.

Retention keeps the file from growing without bound. Once the indexes no
longer fit in memory, every ingest reads them from disk, so an unbounded
database costs CPU and disk I/O even while idle. Deleted space is reused by new
data; the file itself does not shrink. To reclaim it, stop Pocketfuse and run
`sqlite3 pocketfuse.db VACUUM`, or delete the file to start fresh.
