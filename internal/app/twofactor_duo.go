package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// duoChallengeTimeout is how long a Duo prompt stays usable: Vaultwarden's
// signed request and Duo OIDC state both expire after five minutes.
var duoChallengeTimeout = 5 * time.Minute

// duoLegacyResult is what the local Duo browser page reports back.
type duoLegacyResult struct {
	Token string
	Err   string // "timeout", "cancelled", "unavailable", "failed"
}

// duoLegacySession is a one-shot loopback page opened in the system browser
// for older servers whose Duo challenge is a Host and Signature (Duo Web).
// The page embeds only Duo's own frame; the Duo response comes back to this
// process over 127.0.0.1.
type duoLegacySession struct {
	URL    string
	cancel context.CancelFunc
	done   <-chan duoLegacyResult
}

func (s *duoLegacySession) Cancel() {
	if s != nil && s.cancel != nil {
		s.cancel()
	}
}

func (s *duoLegacySession) Wait() duoLegacyResult {
	if s == nil {
		return duoLegacyResult{Err: "unavailable"}
	}
	return <-s.done
}

type duoPageTexts struct {
	Title   string
	Prompt  string
	Success string
	Failure string
}

// duoLegacyResponse is the shape Vaultwarden's legacy Duo validation wants:
// the Duo AUTH response plus the server's APP signature, joined by ":".
var duoLegacyResponse = regexp.MustCompile(`^AUTH\|[A-Za-z0-9+/=]+\|[A-Za-z0-9+/=]+:APP\|[A-Za-z0-9+/=]+\|[A-Za-z0-9+/=]+$`)

type duoLegacyTokenReply struct {
	Token string `json:"token"`
	Error string `json:"error"`
}

// startDuoLegacySession starts a loopback HTTP server that serves the Duo
// prompt page and waits up to timeout for the browser to post its response.
func startDuoLegacySession(host, duoSig, appSig string, timeout time.Duration, text duoPageTexts) (*duoLegacySession, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	addr := ln.Addr().String()
	nonce, err := randomLoopbackNonce()
	if err != nil {
		_ = ln.Close()
		return nil, err
	}
	basePath := "/" + nonce + "/"
	pageURL := "http://" + addr + basePath
	page, err := buildDuoLegacyPage(host, duoSig, appSig, nonce, text)
	if err != nil {
		_ = ln.Close()
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	results := make(chan duoLegacyResult, 1)
	var sendOnce sync.Once
	send := func(res duoLegacyResult) {
		sendOnce.Do(func() {
			select {
			case results <- res:
			default:
			}
		})
	}

	mux := http.NewServeMux()
	mux.HandleFunc(basePath, func(w http.ResponseWriter, r *http.Request) {
		if r.Host != addr {
			http.NotFound(w, r)
			return
		}
		switch r.URL.Path {
		case basePath:
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Referrer-Policy", "no-referrer")
			if r.Method == http.MethodGet {
				_, _ = io.WriteString(w, page)
			}
		case basePath + "result":
			handleDuoLoopbackReply(w, r, addr, func(reply duoLegacyTokenReply) {
				if strings.TrimSpace(reply.Error) != "" {
					send(duoLegacyResult{Err: classifyDuoPageError(reply.Error)})
					return
				}
				token := strings.TrimSpace(reply.Token)
				if !duoLegacyResponse.MatchString(token) {
					send(duoLegacyResult{Err: "failed"})
					return
				}
				send(duoLegacyResult{Token: token})
			})
		case basePath + "error":
			handleDuoLoopbackReply(w, r, addr, func(reply duoLegacyTokenReply) {
				send(duoLegacyResult{Err: classifyDuoPageError(reply.Error)})
			})
		default:
			http.NotFound(w, r)
		}
	})

	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := server.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			send(duoLegacyResult{Err: "unavailable"})
		}
	}()
	done := make(chan duoLegacyResult, 1)
	go func() {
		var res duoLegacyResult
		select {
		case res = <-results:
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				res.Err = "timeout"
			} else {
				res.Err = "cancelled"
			}
		}
		cancel()
		shutCtx, shutCancel := context.WithTimeout(context.Background(), time.Second)
		_ = server.Shutdown(shutCtx)
		shutCancel()
		_ = ln.Close()
		done <- res
	}()
	return &duoLegacySession{URL: pageURL, cancel: cancel, done: done}, nil
}

func handleDuoLoopbackReply(w http.ResponseWriter, r *http.Request, addr string, onReply func(duoLegacyTokenReply)) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+addr {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var reply duoLegacyTokenReply
	if err := json.NewDecoder(r.Body).Decode(&reply); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	onReply(reply)
	w.WriteHeader(http.StatusNoContent)
}

func classifyDuoPageError(raw string) string {
	lower := strings.ToLower(raw)
	switch {
	case strings.Contains(lower, "cancel") || strings.Contains(lower, "denied") || strings.Contains(lower, "abort"):
		return "cancelled"
	case strings.Contains(lower, "timeout") || strings.Contains(lower, "timed out") || strings.Contains(lower, "expired"):
		return "timeout"
	case strings.Contains(lower, "not configured") || strings.Contains(lower, "unavailable"):
		return "unavailable"
	default:
		return "failed"
	}
}

func randomLoopbackNonce() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// parseCallbackURL accepts the deep-link schemes the app registers for
// browser callbacks. No other scheme or embedded credentials are allowed.
func parseCallbackURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	switch strings.ToLower(u.Scheme) {
	case "bitwarden", "vanguard":
	default:
		return nil, errors.New("not a callback scheme")
	}
	if u.User != nil {
		return nil, errors.New("callback has credentials")
	}
	return u, nil
}

type duoPageData struct {
	Title   string
	Prompt  string
	Success string
	Failure string
	Host    string
	DuoSig  string
	AppSig  string
	Nonce   string
}

var duoLegacyPageTemplate = template.Must(template.New("duo").Parse(`<!doctype html>
<html>
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; frame-src https://{{.Host}}; script-src 'nonce-{{.Nonce}}'; connect-src 'self'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'">
<title>{{.Title}}</title>
<style>
body { font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif; margin: 0; padding: 28px; color: #111827; background: #f8fafc; }
h1 { font-size: 20px; margin: 0 0 6px; }
p { font-size: 14px; color: #475569; margin: 0 0 16px; }
#duo-frame iframe { width: 100%; min-height: 520px; border: 0; background: #fff; border-radius: 10px; }
#msg { margin-top: 14px; }
</style>
</head>
<body>
<h1>{{.Title}}</h1>
<p id="prompt">{{.Prompt}}</p>
<div id="duo-frame"></div>
<p id="msg" role="status"></p>
<script nonce="{{.Nonce}}">
(function () {
  var host = {{.Host}};
  var tx = {{.DuoSig}};
  var appSig = {{.AppSig}};
  var duoOrigin = "https://" + host;
  var basePath = "/" + {{.Nonce}} + "/";
  var done = false;
  var msg = document.getElementById("msg");
  function post(path, body) {
    return fetch(path, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body)
    });
  }
  function finish(token) {
    if (done) { return; }
    done = true;
    post(basePath + "result", { token: token }).catch(function () {});
    msg.textContent = {{.Success}};
  }
  function fail(reason) {
    if (done) { return; }
    done = true;
    post(basePath + "error", { error: String(reason || "failed").slice(0, 200) }).catch(function () {});
    msg.textContent = {{.Failure}};
  }
  var frame = document.createElement("iframe");
  frame.title = "Duo";
  frame.src = duoOrigin + "/frame/web/v1/auth?tx=" + encodeURIComponent(tx) +
    "&parent=" + encodeURIComponent(window.location.href) + "&v=2.9";
  document.getElementById("duo-frame").appendChild(frame);
  window.addEventListener("message", function (event) {
    if (event.origin !== duoOrigin || typeof event.data !== "string") { return; }
    var data = event.data;
    if (/^AUTH\|[A-Za-z0-9+/=]+\|[A-Za-z0-9+/=]+$/.test(data)) {
      finish(data + ":" + appSig);
      return;
    }
    if (/^ERR\|[\w\s.()]+$/.test(data)) {
      fail(data);
      return;
    }
    if (data.indexOf("DUO_OPEN_WINDOW|") === 0) {
      var target = data.slice("DUO_OPEN_WINDOW|".length);
      try {
        var u = new URL(target);
        if (u.protocol === "https:" && /(^|\.)(duosecurity\.com|duofederal\.com|duo\.com)$/.test(u.hostname)) {
          window.location.href = target;
        }
      } catch (_) {}
    }
  });
})();
</script>
</body>
</html>
`))

func buildDuoLegacyPage(host, duoSig, appSig, nonce string, text duoPageTexts) (string, error) {
	var b strings.Builder
	err := duoLegacyPageTemplate.Execute(&b, duoPageData{
		Title:   text.Title,
		Prompt:  text.Prompt,
		Success: text.Success,
		Failure: text.Failure,
		Host:    host,
		DuoSig:  duoSig,
		AppSig:  appSig,
		Nonce:   nonce,
	})
	if err != nil {
		return "", fmt.Errorf("building the Duo page: %w", err)
	}
	return b.String(), nil
}
