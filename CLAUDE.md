# gokit

Shared Go packages for the pontiki-ab services. Module `github.com/pontiki-ab/gokit/v3`, Go 1.27, no binary. Read [README.md](README.md) first. It holds the rules a caller of each package must know, and the release policy.

## Layout

| Path | Content |
|---|---|
| `anthropic/`, `openai/`, `gemini/` | one LLM client per provider on `net/http`: request and response types, prices and cost per call, `APIError` with the quota rule, `RetryOn`. `testdata/` holds recorded API answers |
| `retryhttp/` | `http.RoundTripper` that retries by a `Policy` from the request context or from `WithDefaultPolicy`, and `ParseRetryAfter` |
| `crawlhttp/` | `New`: the `*http.Client` of a crawler, with Chrome headers, retries and a wait between two requests to one host. `Transport`: the header layer alone |
| `httpclient/` | `Send`: one request with a bounded answer body, `ErrTooLarge` and `*StatusError` |
| `httpserver/` | root mux with probes and `/metrics`, server timeouts and graceful shutdown, request middleware, CORS, bearer auth, problem answers, `WriteJSON`, `WriteError`, `ReadJSON`, `DecodeJSON`, `ReadBody`, `ClientIP` |
| `oapivalidate/` | middleware that checks requests against an OpenAPI spec and answers a broken request with a problem |
| `fault/` | error classes, the HTTP status of each class, and the client-safe detail text |
| `googleid/` | Google ID token check |
| `authtoken/` | random bearer token, its SHA-256 hash and the 30-day session rule with hourly renewal |
| `linktoken/` | HMAC-SHA256 signed token for mailed links: `New`, `Sign`, `Parse`, `ErrInvalid` |
| `turnstile/` | Cloudflare Turnstile token check |
| `secretbox/` | AES-256-GCM seal and open |
| `zapx/` | zap logger on stdout, the redacting core, and `WithSink` with `SinkCore` for an extra store of log entries |
| `flagenv/` | fills a `flag.FlagSet` from environment variables, `List` flag value |
| `promreg/` | Prometheus registry with the Go, process and build-info collectors |
| `jobmetrics/` | run count, duration and last success time of a background job |
| `pgretry/` | `*sql.DB` on the pgx driver that retries a failed dial for up to 15 s |
| `pgstore/` | `Open`, `Migrate`, transactions, query helpers, constraint errors and paged lists that every service store shares. `testdata/migrations/` feeds its tests |
| `pglock/` | Postgres session advisory locks: `Acquire`, `Release`, and `Run` for a worker loop that one replica runs at a time |
| `pgstoretest/` | test only. `NewDB` gives a test its own migrated database through `pgsandbox` |
| `ratelimit/` | Redis fixed-window `Limiter` that fails open, `Result` with the IETF rate limit headers, and `Middleware` that answers 429. Limits and key functions stay in each app |
| `fakehttp/` | test only. Recording fake HTTP server with canned replies |
| `internal/backoff/` | the backoff ceiling and the context-aware sleep that `retryhttp`, `pgretry` and `pglock` share |
| `internal/httpbody/` | `Peek` reads up to 64 KiB of a response body and puts it back. `RetryOn` of the three LLM clients uses it to read the body of a 429 |

## Workflow

- Run `make ci` after every step. The `pgstore`, `pglock` and `pgstoretest` tests need `PGSANDBOX_DSN` or a Docker daemon.
- Before you change an exported name, a default or a behaviour, check how each consumer uses it. README.md "Releases" holds the search that lists the consumers.
- Give each PR the release label that README.md "Releases" names for the change.
- A new package gets a row in the README table and in the layout table above. It also gets a README section when a caller must know a rule that its signatures do not show.

## Conventions

- Production code never imports `fakehttp` or `pgstoretest`. Their package comments say so.
- `.golangci.local.yaml` holds the lint changes on top of the canonical gha config. Do not add a `.golangci.yaml`.
