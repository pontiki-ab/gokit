# gokit

Shared Go packages for pontiki-ab services.

```bash
go get github.com/pontiki-ab/gokit/v3@latest
```

| Package | What it does |
|---|---|
| `retryhttp` | `http.RoundTripper` that retries by a policy the caller puts on the request context. Jittered backoff or fixed delays. Honors `Retry-After`. `WithDefaultPolicy` sets a policy for requests that carry none. `ParseRetryAfter` reads the header. |
| `openai` | OpenAI client on `net/http`: Responses API for text, image input and strict JSON schema output, Images API for generate and edit, usage and cost per call. |
| `gemini` | Gemini client on `net/http`: Interactions API for images with inline references, `store` off, usage and cost per call. |
| `anthropic` | Claude client on `net/http`: Messages API for text with JSON schema output and inline image input, usage and cost per call. |
| `pgretry` | `*sql.DB` on the pgx driver that retries a failed dial for up to 15 s, for example while a CloudNativePG switchover has no primary. Never retries once a statement may have reached the server. |
| `pglock` | Postgres session advisory lock. `Acquire` and `Release` for one-off work such as migrations. `Run` keeps a function running while this process holds the lock, so one replica at a time runs a worker loop. |
| `pgstore` | Postgres code every service store shares: `Open` with dial retry, pool caps and timestamptz in UTC, `Migrate` under an advisory lock, `WithTx`, `Query`, `Collect`, constraint error checks and paged `List` with `NewPage`. |
| `pgstoretest` | Test-only. `NewDB` hands a test its own database, migrated with `pgstore.Migrate`, through `pgsandbox`. |
| `zapx` | zap logger with JSON on stdout. Cores that redact secret fields, and `WithSink` to add a store such as a database table to an existing logger. |
| `httpserver` | Root mux with `/healthz`, `/readyz` and `/metrics`, request middleware with panic recovery, bearer auth, CORS, RFC 9457 problems with an optional code, JSON answers, response and error helpers with a logger, a strict JSON body decoder, server timeouts with defaults, graceful shutdown. |
| `fault` | Error classes such as `ErrNotFound` and `ErrInvalid`, the HTTP status of each, and a client-safe detail text. |
| `oapivalidate` | Middleware that checks each request against an OpenAPI spec and answers a broken request with a problem. |
| `crawlhttp` | `*http.Client` of a crawler that reads public web pages: the headers of desktop Chrome on Windows, retries of transport errors, 429 and 5xx with fixed delays, and an optional wait between two requests to one host. |
| `httpclient` | `Send` runs a request and returns the body of a 2xx answer. An answer over the limit returns `ErrTooLarge`. Another status returns a `*StatusError` with status, headers and body. |
| `turnstile` | Verifies a Cloudflare Turnstile token. Checks the allowed hosts and actions when set, bounds the answer, and tells a rejected token (`ErrFailed`) from an unreachable Cloudflare (`ErrUnavailable`). |
| `ratelimit` | Redis fixed-window rate limiter that fails open, the IETF `RateLimit-Policy` and `RateLimit` headers, and `Middleware` that answers 429 with a problem. The caller supplies the key function and the windows. |
| `fakehttp` | Test-only recording fake HTTP server. See the section below. |
| `secretbox` | AES-256-GCM seal and open with a base64 32-byte key. |
| `googleid` | Verifies a Google ID token: signature, issuer, audience, expiry and a verified email. |
| `authtoken` | Random bearer token, its SHA-256 hash for storage, and the lifetime rule of a sign-in session: 30 days, renewed at most once an hour. |
| `linktoken` | Signs the token of a mailed link: base64url payload, ".", base64url HMAC-SHA256. The caller defines the claims and checks expiry. `Parse` returns `ErrInvalid` for a forged or malformed token. |
| `flagenv` | Fills a `flag.FlagSet` from environment variables, then from the command line. The usage of each flag names its variable. `List` is a comma-separated flag value. |
| `promreg` | Prometheus registry with the Go, process and build-info collectors. |
| `jobmetrics` | Run count, duration and last-success time of a background job, labelled by `task`. Tasks of one namespace share the vectors. |

- No package holds global state. Every constructor takes its dependencies, including the logger.
- `openai`, `gemini` and `anthropic` do not retry. Give them an `*http.Client` whose transport is `retryhttp`.

```go
b, err := httpclient.Send(hc, req, 1<<20) // ErrTooLarge over 1 MiB, *StatusError outside 2xx

v := turnstile.New(hc, turnstile.VerifyURL, secret, "www.example.com", "contact", "signup")
err = v.Verify(ctx, token, remoteIP) // errors.Is ErrFailed: reject, ErrUnavailable: try later
```

## authtoken

`New` makes a token for the client. The database stores only `Hash(token)`. `Check` reads the session row and tells the caller whether to renew it.

```go
renew, err := authtoken.Check(s.LastUsedAt, s.ExpiresAt, now) // errors.Is ErrExpired: reject
if err == nil && renew {
	err = store.Renew(ctx, s.ID, now, now.Add(authtoken.SessionTTL))
}
```

## crawlhttp

`New` returns an `*http.Client` for crawling public web pages. Each request carries the headers of desktop Chrome on Windows. A header the request sets wins.

```go
hc := crawlhttp.New(crawlhttp.Options{
	AttemptTimeout: 30 * time.Second,                                  // wait for the response headers of one attempt
	RetryDelays:    []time.Duration{0, time.Second, 10 * time.Second}, // one retry per entry
	HostInterval:   time.Second,                                       // 0 sends requests to one host without a wait
})
hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
b, err := httpclient.Send(hc, req, 2<<20)
```

- A GET carries the fetch metadata of a page the user opens from the address bar: `Sec-Fetch-Mode: navigate` and its siblings. icabanken.se answers 403 and sambla.se answers 429 without them.
- Every other method carries an `Accept` that puts JSON first, and no fetch metadata.
- The Chrome version follows the two-week release schedule from the clock, so the `User-Agent` does not age.
- `Accept-Language` asks for Swedish first.
- `Transport(next)` is the header layer alone. A crawler with its own transport, retries and waits wraps that transport in it. A request header with a nil value drops that browser header.
- The client leaves `Accept-Encoding` to the Transport, which asks for gzip and decompresses the answer.
- It retries a transport error, a 429 and a 5xx after each entry of `RetryDelays`. It also retries an attempt that hit `AttemptTimeout`. A `Retry-After` header replaces the delay, capped at the last entry.
- `Timeout` allows every attempt its full `AttemptTimeout` plus the delays.
- It follows redirects like `http.Client`. Set `CheckRedirect` for another rule.
- It has no cookie jar.

## fakehttp

`fakehttp` is for tests only. Production code must not import it.

It starts an `httptest` server that records every request, with method, host, path, raw path, query, headers and body. `Path` is decoded. `RawPath` is the escaped path as the client sent it, so a request for `/a%2Fb` has `Path` `/a/b` and `RawPath` `/a%2Fb`. `Server.Client` returns a client with its own transport, so parallel tests do not share the connection pool of `http.DefaultTransport`.

```go
routes := &fakehttp.Routes{}
routes.On("POST", "/v1/responses", fakehttp.Reply{Status: 429}, fakehttp.Reply{Body: `{"id":"r1"}`})
srv := fakehttp.New(t, routes)

c := openai.NewClient(srv.URL+"/v1/", "sk-test", srv.Client(), prices, logger)
// ... call c ...
got := srv.Find("POST", "/v1/responses")
```

`Routes.On` answers each call with the next reply and repeats the last one. A route without replies answers 404. `Server.FailNext` makes the next request for one method and path fail with a given reply, whatever the handler is.

## Config and metrics

```go
fs := flag.NewFlagSet("alerts-api", flag.ContinueOnError)
fs.StringVar(&c.DatabaseURL, "database-url", "", "Postgres URL")
fs.TextVar(&c.LogLevel, "log-level", zapcore.InfoLevel, "debug, info, warn or error")
fs.Var((*flagenv.List)(&c.AllowedEmails), "allowed-emails", "comma-separated emails")

env := flagenv.Env{
	Prefix: "ALERTS_", // --log-level reads ALERTS_LOG_LEVEL
	Rename: map[string]string{"database-url": "DATABASE_URL"},
	Lookup: os.LookupEnv,
}
if err := env.Parse(fs, os.Args[1:]); err != nil {
	return err // a bad log level stops the start
}

reg := promreg.New()
poll := jobmetrics.New(reg, "alerts", "grafana_poll")
start := time.Now()
err := pollOnce(ctx)
poll.Observe(start, err)
```

`env.Name("log-level")` returns the variable name of a flag, here `ALERTS_LOG_LEVEL`. `Parse` uses it too. Use it to log or document the names.

The `jobmetrics` label is `task`. Prometheus renames an app label `job` to `exported_job`.

## zapx

```go
logger := zapx.New(zapx.Options{Level: c.LogLevel})
logger = zapx.WithSink(logger, logStore, zapcore.WarnLevel)
```

- `New` writes JSON to stdout, adds the caller, adds a stack trace from ERROR up, and redacts the fields that `DefaultRedactKeys` names.
- Redaction matches field keys only, without case, also inside objects, arrays and maps. A token inside a message, an error text or a URL stays visible.
- `WithSink` calls `Sink.Write` on the goroutine that logs, with a timeout of 5 s per entry. A slow sink slows every log call at or above `minLevel`.
- `WithSink` drops the errors of `Sink.Write`. For another timeout or an error callback, wrap `SinkCore` with `WithTimeout` and `OnError` in `Redacting` and tee it into the logger.
- The `keys` of `WithSink` replace `DefaultRedactKeys` for the sink. Name the default keys too when you add one.
- Fields that the logger got from `With` before `WithSink` do not reach the sink. Call `WithSink` first.

## httpserver

```go
r := chi.NewRouter()
r.Use(httpserver.Middleware(logger)...)
r.Use(httpserver.CORS(cors.Options{AllowedOrigins: origins}))
r.Use(auth)
r.NotFound(httpserver.NotFound)
r.MethodNotAllowed(httpserver.MethodNotAllowed)
api := gen.HandlerWithOptions(h, gen.ChiServerOptions{BaseRouter: r, ErrorHandlerFunc: httpserver.BadParameter})

srv := httpserver.New(httpserver.Options{Addr: ":8080", API: api, Logger: logger})
err := srv.Run(ctx)
```

| Helper | What it does |
|---|---|
| `Middleware` | Request ID, one INFO log line per request with the chi route pattern in `route`, panic recovery. A panic logs at ERROR with its stack and request ID, and answers a 500 problem. |
| `AddLogFields` | Adds fields to the request log line of `Middleware`, such as the caller ID that an inner auth middleware verified. Outside `Middleware` it does nothing. |
| `CORS` | `github.com/go-chi/cors` with the given options. It answers a preflight with 204 before later middleware, because a preflight carries no credentials. An empty `AllowedOrigins` with no `AllowOriginFunc` allows no origin, so pass `[]string{"*"}` to allow every origin. |
| `NotFound`, `MethodNotAllowed`, `BadParameter` | 404, 405 and 400 problems for the chi router and the oapi-codegen parameter binder. |
| `WriteProblem` | RFC 9457 `application/problem+json` answer. It always sends `detail`, `instance` and `code`, with `null` for an empty value. |
| `WriteJSON` | `WriteJSON(w, r, logger, status, v)` encodes the whole value before it writes. An encode failure logs ERROR "encode response" and answers a 500 problem, never a cut-off 200. A failed write to the client is dropped. |
| `WriteError` | `WriteError(w, r, logger, err, code)` answers with the status of `fault.Status`, the detail of `fault.Detail`, the problem `code` and the request path as `instance`. A 500 logs ERROR "request failed" and sends no detail and no code. Another 5xx logs WARN and sends both. A 4xx logs nothing. A `context.Canceled` error on an ended request context logs nothing. |
| `BearerAuth`, `BearerToken` | Bearer token check, and the token of an `Authorization: Bearer` header. |
| `ClientIP` | `Cf-Connecting-Ip`, else the peer address. Use it only behind Cloudflare, because any client can set that header. |
| `DecodeJSON` | Decodes a body of one JSON value and rejects unknown fields. Every error wraps `fault.ErrMalformed`. The option `Lenient` accepts unknown fields and bytes after the first value. Use it for a body from a sender you do not control, such as Radarr or Sonarr. |
| `ReadJSON` | `DecodeJSON`, and on failure a `WriteError` answer with an empty code. It returns false then. |
| `ReadBody` | Reads the whole body. An error wraps `fault.ErrMalformed`, so a body over an `http.MaxBytesReader` limit stays a 413. |

`WriteJSON` and `WriteError` log with the fields `method`, `path`, `request_id` and `error`.

- When its context ends, `Run` keeps serving for `ShutdownDelay`, 5 s by default. Then it drains for `DrainTimeout`, 20 s by default. Kubernetes removes a terminating pod from the Service at once, but Envoy Gateway sends it requests for a few more seconds. The delay keeps those requests from failing. `/readyz` answers 503 during the delay, but Kubernetes does not wait for that probe. Keep the sum below the pod's `terminationGracePeriodSeconds`, 30 s by default. Tests set `ShutdownDelay: -1` to stop at once.
- Leave `Options.Ready` nil unless the pod has state of its own that can break, such as a SQLite file on its own volume. Never check Postgres, Redis or another service that every replica shares. When it is down, every pod fails the probe at once, the Service has no endpoints, and the gateway answers 503 for the whole host.

## fault

A package names its own errors on top of the shared classes. `httpserver.WriteError` picks the status from the class and shows the client only the detail text. An error with no class is a 500 with no detail.

```go
var ErrNameTaken = fault.New(fault.ErrConflict, "brand", "name taken")

func (h *Handlers) create(w http.ResponseWriter, r *http.Request) {
	brand, err := h.svc.Create(r.Context())
	if err != nil {
		httpserver.WriteError(w, r, h.logger, err, "brand_failed") // ErrNameTaken: 409, detail "name taken"
		return
	}
	httpserver.WriteJSON(w, r, h.logger, http.StatusCreated, brand)
}
```

| Class | Status |
|---|---|
| `ErrMalformed` | 400 |
| `ErrUnauthenticated` | 401 |
| `ErrForbidden` | 403 |
| `ErrNotFound` | 404 |
| `ErrConflict` | 409 |
| `ErrTooLarge`, or a `*http.MaxBytesError` anywhere in the chain | 413 |
| `ErrInvalid` | 422 |
| `ErrRateLimited` | 429 |
| `ErrUnavailable` | 503 |
| no class | 500 |

- `New` accepts any error as the class. An app keeps a class that has no status, such as a job error that no retry can fix, in its own code.
- `Detail` returns `""` when no error in the chain came from `New` or `Newf`.

## oapivalidate

```go
spec, err := gen.GetSpec()
if err != nil {
	return err
}
r.Use(limitBody) // http.MaxBytesReader, so a large body answers 413
r.Use(oapivalidate.Middleware(spec, oapivalidate.Options{Prefix: "/api", Logger: logger}))
```

| Request | Status | Detail |
|---|---|---|
| Body over the `http.MaxBytesReader` limit | 413 | the validator error |
| Known path, other method | 405 | `method not allowed on this route` |
| Unknown path | 404 | `no such route` |
| Body value that breaks a schema rule, such as `pattern`, `minimum`, `enum` or `additionalProperties` | 422 | first line of the validator error |
| Any other break, such as JSON that does not parse, a missing property, a wrong type or a bad parameter | 400 | first line of the validator error |
| Validator failure | 500 | none, logged at ERROR unless the client hung up |

- It skips the security requirements of the spec. Authentication runs as its own middleware.
- It never writes schema defaults into the request, so a handler sees the bytes the client sent.
- It sets `spec.Servers` to nil, so a request to any host matches. It panics when it cannot build a router from the spec.
- The detail can quote a value the client sent. An API whose request values must stay out of answers needs its own error handler.

## pglock

```go
l, err := pglock.Acquire(ctx, db, migrationLockKey, logger)
if err != nil {
	return err
}
defer l.Release()
```

```go
pglock.Run(ctx, db, workerLockKey, logger, func(ctx context.Context) error {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		poll(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
})
```

- A process waits for the lock with `pg_try_advisory_lock` every 5 s. Between two tries its connection is idle, with no query, no open transaction and no lock wait. So a standby replica trips no Postgres alert for long transactions or lock waiters. It logs "waiting for advisory lock" once when the wait starts.
- The next process takes the lock up to one poll interval after the holder lets go. `pglock.WithPollInterval(time.Second)` changes the interval for `Acquire` and `Run`. `pgstore.Migrate` polls every 1 s.
- The holder keeps the session lock on an idle connection. It logs "holding advisory lock".
- `Run` pings the lock connection every 5 s. When a ping fails, Postgres may already have given the lock to another process, so `Run` cancels the function's context.
- `Run` then queues for the lock again, with a wait from 1 s doubling to 10 s. It logs at INFO, and at ERROR once the outage passes 1 minute. A CloudNativePG switchover takes about 10 s, so it writes no WARN line.
- When the function returns before `ctx` ends, `Run` releases the lock, logs the error at WARN and queues again after 1 s.
- Each lock holds one connection of the pool. Size `SetMaxOpenConns` for it.

## pgstore

Each service embeds its sql-migrate files in a `migrations` folder and passes that `embed.FS` as is.

```go
//go:embed migrations/*.sql
var FS embed.FS
```

```go
db, err := pgstore.Open(ctx, dsn, 10, logger)
if err != nil {
	return err
}
if err := pgstore.Migrate(ctx, db, data.FS, migrationLockKey, logger); err != nil {
	return err
}

res, err := pgstore.List(ctx, db, pgstore.Page{Offset: 20, Limit: 10}, scanUser,
	`SELECT id, email FROM users WHERE role = $1 ORDER BY email`, role)
```

```go
func TestUsers(t *testing.T) {
	db := pgstoretest.NewDB(t, 19, data.FS)
	// ...
}
```

- `Open` pings for up to 30 s, which outlasts a CloudNativePG switchover. Open and idle connections are both capped at `maxConns`.
- `Open` scans every timestamptz in UTC. Tests that compare whole structs build their times in `time.UTC`.
- `Migrate` holds one connection for the lock while sql-migrate runs on a second. It logs INFO "migrations applied" with `count`.
- `NewPage(offset, limit, defaultLimit)` builds a `Page` from optional query parameters. A nil offset is 0, a nil limit is `defaultLimit`, and an explicit value stays as it is, 0 included.
- `Page.Limit` 0 means no limit. `List` counts all rows in a second query.
- `IsConflict` covers unique, foreign key and exclusion violations: 23505, 23503 and 23P01. Each service maps it to its own error.
- `pgstoretest.NewDB` migrates one template database per set of migration files. Each test gets a copy of it. `pgsandbox` needs `PGSANDBOX_DSN` or a Docker daemon.

## LLM clients

`openai`, `gemini` and `anthropic` share one shape. Each provider package has its own `RetryOn`. Put it in the retry policy of the client for that provider:

```go
hc := &http.Client{Transport: retryhttp.New(nil, retryhttp.WithDefaultPolicy(retryhttp.Policy{
	Attempts: 3, Base: time.Second, Max: 30 * time.Second,
	RetryOn: openai.RetryOn,
}))}
c := openai.NewClient(openai.DefaultBaseURL, apiKey, hc, prices, logger)
resp, err := c.Respond(ctx, openai.Request{Model: "gpt-5-mini", Input: "Hello"})
```

- **Quota rule.** An exhausted quota fails the same way until the provider resets it or someone pays. `APIError.QuotaExhausted` reports it, `Retryable` is false for it, and `RetryOn` does not retry it. `retryhttp.DefaultRetryOn` sees only the status and retries every 429.

  | Package | Exhausted quota |
  |---|---|
  | `openai` | 429 with code `insufficient_quota`, `project_spend_limit_exceeded`, `organization_spend_limit_exceeded`, `organization_usage_limit_exceeded` or `credit_balance_exhausted`, or type `insufficient_quota` |
  | `gemini` | 429 with code `quota_exceeded`, or 402 for a used-up Prepay credit balance |
  | `anthropic` | 429 with `error.details.error_code` `enforced_spend_limit_reached` or `contract_spend_limit_reached`, 402 with `linked_organization_spend_limit_reached` |

- **`ParseAPIError`** turns the status and body of a non-200 answer into an `*APIError`, for callers that send their own requests to the same API.
- **`ErrIncomplete`** comes with the result, so the caller can record usage and cost. In `openai` and `anthropic`, `Response.Text` holds the partial answer.
- **`openai.StrictObject`** builds a strict JSON schema object: every property required, no other property allowed.

## Releases

Every PR carries exactly one of the labels `major`, `minor`, `patch` and `skip-release`. The `release label` check fails a PR without one. On each merge to `main`, the release workflow tags the next version. The strongest label of all PRs merged since the last tag picks the bump. When they all carry `skip-release`, it tags nothing.

| Change | Label |
|---|---|
| Removed or changed exported API, or a behaviour change a consumer sees only at run time, such as a new default | `major` |
| New package, function, option or field | `minor` |
| Fix that keeps the API and the documented behaviour | `patch` |
| Docs, tests or CI only | `skip-release` |

Renovate merges minor and patch bumps of gokit in every consumer once CI passes, without review. That is why a change that only shows at run time is a major.

A breaking change ships like this:

- One major release holds a whole batch of breaking changes, so each consumer changes its imports once per batch.
- A major bump also changes the module path. `v3` needs `module github.com/pontiki-ab/gokit/v3` in `go.mod` and new import paths, or `go get` rejects the tag.
- Prepare one PR per consumer before the major merges. Each consumer then moves as soon as the tag exists. This search lists the consumers of every version:

  ```bash
  gh search code --owner pontiki-ab 'github.com/pontiki-ab/gokit' --filename go.mod
  ```

- Turn off Renovate auto-merge for that bump. The gha Renovate workflow merges a major PR when its Copilot check answers SAFE. Close any gokit major PR that Renovate opens in a consumer, and merge the prepared PR instead.
