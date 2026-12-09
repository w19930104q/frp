# Dashboard Audit Logs

frps and frpc can record management-panel operations in a bounded,
persistent audit trail. Each record contains the operator, time, normalized
action, target object, result, source IP, user agent, and small non-sensitive
details such as a configuration body digest.

## Configuration

The audit store is configured under `webServer.audit` in both `frps.toml`
and `frpc.toml`.

```toml
[webServer.audit]
path = "/var/log/frp/audit.jsonl"
maxRecords = 100000
```

- `path` is a JSON Lines file. Records are appended asynchronously and the
  file is compacted when retention exceeds the cap.
- `maxRecords` is the maximum number of records retained by the store. When
  the cap is reached, the oldest records are evicted first. The default is
  `100000`.
- If `path` is omitted when starting with a configuration file, frp uses
  `frps-audit.jsonl` or `frpc-audit.jsonl` in the configuration file
  directory. Library embedders and tests can pass an explicit path to
  `audit.NewStore`.

The dashboard page is available at `#/audit` in both the frps and frpc web
UIs.

## Query API

Both panels expose:

```http
GET /api/audit-logs?operator=admin&startTime=1700000000000&endTime=1700000100000&page=1&pageSize=100
```

Aliases:

- `GET /api/audit`
- `GET /api/audit/logs`
- frps also exposes the v2 envelope endpoint `GET /api/v2/audit-logs`

Query parameters:

- `operator`: exact operator match, case-insensitive.
- `action`: normalized action such as `login`, `proxy.delete`,
  `proxy.enable`, `proxy.disable`, `config.update`, or `config.reload`.
- `startTime` and `endTime`: Unix milliseconds. Unix seconds, RFC3339, and
  `YYYY-MM-DD` are also accepted; a date-only `endTime` means the end of
  that day.
- `page` and `pageSize`: pagination. `pageSize` defaults to `100` and is
  capped at `1000`.
- `limit` and `offset` are supported for direct API use.

The response is newest-first:

```json
{
  "total": 100000,
  "page": 1,
  "pageSize": 100,
  "limit": 100,
  "offset": 0,
  "items": [
    {
      "id": 100000,
      "time": 1765300000000,
      "createdAt": "2026-12-10T00:00:00Z",
      "operator": "admin",
      "action": "proxy.delete",
      "objectType": "proxy",
      "objectId": "example",
      "result": "success",
      "statusCode": 204,
      "ip": "127.0.0.1",
      "userAgent": "..."
    }
  ]
}
```

## Implementation notes

The request path updates an in-memory ring and hands the record to a bounded
write queue. Disk I/O and compaction run on a separate writer goroutine, so
audit recording does not wait for file writes. Querying the newest records
uses the ring directly; filtered queries scan the retained records. The
`pkg/audit` package includes a 100,000-record regression test for the
latest-100 query and concurrent recording.

Configuration bodies and secrets are not copied into audit records. Full
configuration updates may record only the body size and SHA-256 digest.
