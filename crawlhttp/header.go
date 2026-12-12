package crawlhttp

import (
	"fmt"
	"net/http"
	"time"
)

const (
	acceptGet      = "text/html,application/xhtml+xml,application/xml;q=0.9,image/webp,image/apng,*/*;q=0.8,application/signed-exchange;v=b3;q=0.9,application/json"
	acceptOther    = "application/json,text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"
	acceptLanguage = "sv-SE,sv;q=0.9,en-US;q=0.8,en;q=0.7"
)

// Transport returns a RoundTripper that adds the headers of desktop Chrome on Windows to each request, then sends it
// through next. A header the request sets wins. It is the header layer of New for a crawler that keeps its own
// transport, retries and waits.
func Transport(next http.RoundTripper) http.RoundTripper {
	return browser{next: next}
}

type browser struct {
	next http.RoundTripper
}

func (b browser) RoundTrip(req *http.Request) (*http.Response, error) {
	h := browserHeader(req.Method, chromeMajor(time.Now()))
	for k, v := range req.Header {
		h[http.CanonicalHeaderKey(k)] = v
	}
	out := req.Clone(req.Context())
	out.Header = h
	return b.next.RoundTrip(out) //nolint:wrapcheck // a RoundTripper must return the transport error as is
}

// browserHeader leaves out Accept-Encoding, so the Transport asks for gzip and decompresses the answer itself.
// A GET carries the fetch metadata of a page the user opens from the address bar. Without it, icabanken.se answers
// 403 and the Vercel bot check of sambla.se answers 429.
func browserHeader(method string, major int) http.Header {
	h := http.Header{}
	h.Set("User-Agent", fmt.Sprintf("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/%d.0.0.0 Safari/537.36", major))
	h.Set("Sec-Ch-Ua", fmt.Sprintf(`"Chromium";v="%d", "Google Chrome";v="%d", "Not_A Brand";v="99"`, major, major))
	h.Set("Sec-Ch-Ua-Mobile", "?0")
	h.Set("Sec-Ch-Ua-Platform", `"Windows"`)
	h.Set("Accept-Language", acceptLanguage)
	h.Set("Cache-Control", "no-cache")
	if method != http.MethodGet {
		h.Set("Accept", acceptOther)
		return h
	}
	h.Set("Accept", acceptGet)
	h.Set("Sec-Fetch-Dest", "document")
	h.Set("Sec-Fetch-Mode", "navigate")
	h.Set("Sec-Fetch-Site", "none")
	h.Set("Sec-Fetch-User", "?1")
	h.Set("Upgrade-Insecure-Requests", "1")
	return h
}

// chromeMajor estimates the stable Chrome release at now, so the User-Agent does not age. Chrome 153 reached
// stable on 2026-09-08, and a new major ships every two weeks since. Holiday breaks make the estimate run ahead,
// so it claims one release less.
func chromeMajor(now time.Time) int {
	stable153 := time.Date(2026, time.September, 8, 0, 0, 0, 0, time.UTC)
	return 152 + int(now.Sub(stable153)/(14*24*time.Hour))
}
