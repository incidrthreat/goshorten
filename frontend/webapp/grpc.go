package webapp

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	pb "github.com/incidrthreat/goshorten/frontend/pb"
)

// GetURL handles short-code redirect requests.
func (app *App) GetURL(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimPrefix(r.URL.Path, "/")

	c := pb.NewShortenerClient(app.Conn)
	resp, err := c.GetURL(context.Background(), &pb.GetURLRequest{
		Code:           code,
		VisitorIp:      extractIP(r),
		VisitorUa:      r.UserAgent(),
		VisitorReferer: r.Referer(),
	})

	if err != nil {
		q := url.Values{"code": {code}}
		http.Redirect(w, r, "/expired?"+q.Encode(), http.StatusTemporaryRedirect)
		return
	}

	redirectURL, ok := safeRedirectTarget(resp.LongUrl)
	if !ok {
		q := url.Values{"code": {code}}
		http.Redirect(w, r, "/expired?"+q.Encode(), http.StatusTemporaryRedirect)
		return
	}

	// Use the redirect type from the stored URL (default 302)
	redirectType := int(resp.RedirectType)
	if redirectType == 0 {
		redirectType = 302
	}

	// Add X-Robots-Tag header if not crawlable
	if !resp.IsCrawlable {
		w.Header().Set("X-Robots-Tag", "noindex")
	}

	http.Redirect(w, r, redirectURL, redirectType)
}

// extractIP returns the client IP from X-Forwarded-For or RemoteAddr.
func extractIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if idx := strings.Index(xff, ","); idx != -1 {
			return strings.TrimSpace(xff[:idx])
		}
		return strings.TrimSpace(xff)
	}
	if xri := r.Header.Get("X-Real-Ip"); xri != "" {
		return strings.TrimSpace(xri)
	}
	host := r.RemoteAddr
	if idx := strings.LastIndex(host, ":"); idx != -1 {
		host = host[:idx]
	}
	return host
}

// safeRedirectTarget returns the URL to send in the Location header. Only
// http(s) targets are allowed; a bare host is treated as http for links stored
// before the backend normalised schemes. Anything else (javascript:, data:,
// file:, ...) is refused, which guards rows created before the backend began
// rejecting those schemes.
func safeRedirectTarget(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", false
	}
	return u.String(), true
}
