package codex

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

type sessionProxy struct {
	settings string
	close    func()
	status   atomic.Int32
}

func proxyFailure(proxy *sessionProxy) string {
	if proxy == nil {
		return ""
	}
	if status := proxy.status.Load(); status >= 400 {
		return "model proxy HTTP " + strconv.Itoa(int(status))
	} else if status == 0 {
		return "no model proxy upstream response"
	}
	return ""
}

// startSessionProxy routes only this Codex session's requests to the matching OpenAI origin.
// The forward proxy can be selected by a Provider without configuring process environment.
func startSessionProxy(socket, endpoint string, auth json.RawMessage) (*sessionProxy, error) {
	proxy, err := url.Parse(endpoint)
	if err != nil || proxy.Hostname() == "" || proxy.User != nil || proxy.RawQuery != "" ||
		proxy.Fragment != "" || (proxy.Path != "" && proxy.Path != "/") ||
		(proxy.Scheme != "http" && proxy.Scheme != "https") {
		return nil, errors.New("Codex Provider proxy endpoint is invalid")
	}
	var mode authFileShape
	_ = json.Unmarshal(auth, &mode)
	target := url.URL{Scheme: "https", Host: "api.openai.com"}
	baseKey, basePath := "openai_base_url", "/v1"
	if mode.Tokens != nil {
		target.Host = "chatgpt.com"
		baseKey, basePath = "chatgpt_base_url", "/backend-api"
	}
	listener, err := net.Listen("unix", socket)
	if err != nil {
		return nil, errors.New("Codex chroot proxy listener could not bind")
	}
	if err := os.Chmod(socket, 0o600); err != nil {
		_ = listener.Close()
		return nil, err
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = http.ProxyURL(proxy)
	session := &sessionProxy{}
	upstream := &httputil.ReverseProxy{
		Transport: transport,
		ErrorLog:  log.New(io.Discard, "", 0),
		ModifyResponse: func(response *http.Response) error {
			session.status.Store(int32(response.StatusCode))
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			session.status.Store(http.StatusBadGateway)
			http.Error(w, "Codex model proxy upstream error", http.StatusBadGateway)
		},
		Rewrite: func(req *httputil.ProxyRequest) {
			req.SetURL(&target)
			if !strings.HasPrefix(req.Out.URL.Path, basePath+"/") {
				req.Out.URL.Path = basePath + req.Out.URL.Path
				req.Out.URL.RawPath = ""
			}
		},
	}
	server := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: upstream}
	go func() { _ = server.Serve(listener) }()
	session.close = func() {
		_ = server.Close()
		transport.CloseIdleConnections()
	}
	base := "https://127.0.0.1:24680" + basePath
	session.settings = baseKey + " = " + strconv.Quote(base) + "\n"
	return session, nil
}
