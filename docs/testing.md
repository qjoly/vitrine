# Testing

- Go: `go test -race ./...` (HTTP flows in `internal/server`, service logic in `internal/app`).
- SPA: `cd web && npx tsc --noEmit`.
- Browser end-to-end: the Playwright suite in `e2e/`.

## End-to-end suite

```bash
cd e2e
npm ci
npx playwright install chromium
npx playwright test
```

The suite builds the SPA and the binary, starts `vitrine serve` on a free port with a throwaway
SQLite database in the system temp directory, and stops it by PID at the end. It signs in each test
user once (logins are rate limited) and publishes artifacts with a personal access token.

| Variable | Effect |
| --- | --- |
| `E2E_SKIP_WEB_BUILD=1` | Reuse the current `web/dist` (rebuild it after changing `web/`). |
| `E2E_BIN=<path>` | Test an existing binary instead of building one. |
| `E2E_KEEP=1` | Keep the temp directory (database, `server.log`). |

The server log is copied to `e2e/test-results/server.log`; failed tests keep a trace
(`npx playwright show-trace e2e/test-results/<test>/trace.zip`).

Tests marked `test.fail` describe known bugs: remove the mark when fixing one.
