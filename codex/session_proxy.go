package codex

import (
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

// startSessionProxy routes only this Codex session's requests to its one model origin.
// The forward proxy can be selected by a Provider without configuring process environment.
func startSessionProxy(socket, endpoint string, origin modelOrigin) (*sessionProxy, error) {
	proxy, err := url.Parse(endpoint)
	if err != nil || proxy.Hostname() == "" || proxy.User != nil || proxy.RawQuery != "" ||
		proxy.Fragment != "" || (proxy.Path != "" && proxy.Path != "/") ||
		(proxy.Scheme != "http" && proxy.Scheme != "https") {
		return nil, errors.New("Codex Provider proxy endpoint is invalid")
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
		Rewrite: origin.forward,
	}
	server := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: upstream}
	go func() { _ = server.Serve(listener) }()
	session.close = func() {
		_ = server.Close()
		transport.CloseIdleConnections()
	}
	if origin.setting != "" {
		session.settings = origin.setting + " = " + strconv.Quote(proxyListen+origin.base) + "\n"
	}
	return session, nil
}

// forward sends a loopback request to the origin, restoring the path prefix the
// CLI dropped when it was given a base URL.
func (o modelOrigin) forward(req *httputil.ProxyRequest) {
	req.SetURL(o.target)
	if !strings.HasPrefix(req.Out.URL.Path, o.base+"/") {
		req.Out.URL.Path = o.base + req.Out.URL.Path
		req.Out.URL.RawPath = ""
	}
}
