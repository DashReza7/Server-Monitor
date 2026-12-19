package agent

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"infmonitor/internal/model"
)

func TestProxyValidation(t *testing.T) {
	for _, u := range []string{"", "http://127.0.0.1:8080", "https://proxy.example.com:443", "socks5://127.0.0.1:1080", "socks5h://user:secret@127.0.0.1:1080"} {
		if e := ValidateProxy(u); e != nil {
			t.Errorf("rejected %q: %v", u, e)
		}
	}
	for _, u := range []string{"127.0.0.1:1080", "socks5://127.0.0.1", "socks4://127.0.0.1:1080", "vless://user:secret@127.0.0.1:1080", "http://user:secret@127.0.0.1:80/path", "http://user:secret@127.0.0.1:bad"} {
		e := ValidateProxy(u)
		if e == nil {
			t.Errorf("accepted %q", u)
		} else if strings.Contains(e.Error(), "secret") {
			t.Errorf("error exposes the proxy password: %v", e)
		}
	}
}

// testProxy records the requested destinations and forwards all of them to target.
type testProxy struct {
	mu     sync.Mutex
	seen   []string
	target string
}

func (p *testProxy) tunnel(conn net.Conn, reader io.Reader, destination string, accepted []byte) {
	p.mu.Lock()
	p.seen = append(p.seen, destination)
	p.mu.Unlock()
	upstream, e := net.Dial("tcp", p.target)
	if e != nil {
		return
	}
	defer upstream.Close()
	if _, e = conn.Write(accepted); e != nil {
		return
	}
	go func() { _, _ = io.Copy(upstream, reader); upstream.Close() }()
	_, _ = io.Copy(conn, upstream)
}

func (p *testProxy) destinations() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Join(p.seen, ",")
}

func (p *testProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodConnect {
		http.Error(w, "CONNECT expected", 405)
		return
	}
	conn, buffered, e := w.(http.Hijacker).Hijack()
	if e != nil {
		return
	}
	defer conn.Close()
	p.tunnel(conn, buffered, r.Host, []byte("HTTP/1.1 200 OK\r\n\r\n"))
}

func (p *testProxy) serveSOCKS(conn net.Conn) {
	defer conn.Close()
	head := make([]byte, 2)
	if _, e := io.ReadFull(conn, head); e != nil || head[0] != 5 {
		return
	}
	if _, e := io.ReadFull(conn, make([]byte, head[1])); e != nil {
		return
	}
	_, _ = conn.Write([]byte{5, 0})
	request := make([]byte, 5)
	if _, e := io.ReadFull(conn, request); e != nil || request[1] != 1 || request[3] != 3 {
		return // Only CONNECT with a host name: the proxy must do the DNS lookup.
	}
	rest := make([]byte, int(request[4])+2)
	if _, e := io.ReadFull(conn, rest); e != nil {
		return
	}
	host, port := string(rest[:len(rest)-2]), binary.BigEndian.Uint16(rest[len(rest)-2:])
	p.tunnel(conn, conn, net.JoinHostPort(host, strconv.Itoa(int(port))), []byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
}

func TestServerTrafficUsesProxy(t *testing.T) {
	center := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/agent/ingest" || r.Header.Get("Authorization") != "Bearer secret" {
			w.WriteHeader(401)
		}
	}))
	defer center.Close()
	for _, scheme := range []string{"http", "socks5", "socks5h"} {
		t.Run(scheme, func(t *testing.T) {
			proxy := &testProxy{target: center.Listener.Addr().String()}
			listener, e := net.Listen("tcp", "127.0.0.1:0")
			if e != nil {
				t.Fatal(e)
			}
			defer listener.Close()
			if scheme == "http" {
				go func() { _ = http.Serve(listener, proxy) }()
			} else {
				go func() {
					for {
						conn, e := listener.Accept()
						if e != nil {
							return
						}
						go proxy.serveSOCKS(conn)
					}
				}()
			}
			client, e := newClient(scheme + "://" + listener.Addr().String())
			if e != nil {
				t.Fatal(e)
			}
			// The test certificate is valid for example.com, which only the proxy redirects to the test server.
			client.Transport.(*http.Transport).TLSClientConfig = center.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
			defer client.CloseIdleConnections()
			e = send(context.Background(), client, Config{ServerURL: "https://example.com", Credential: "secret"}, []model.Sample{{ID: "one", Time: time.Now().Unix()}})
			if e != nil {
				t.Fatal(e)
			}
			if got := proxy.destinations(); got != "example.com:443" {
				t.Fatalf("proxy saw %q", got)
			}
		})
	}
}

func TestEnrollSavesProxyAndChecksBypassIt(t *testing.T) {
	var mu sync.Mutex
	var proxied []string
	// For plain HTTP a proxy receives the absolute URL and can answer itself.
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		proxied = append(proxied, r.URL.String())
		mu.Unlock()
		w.WriteHeader(201)
		_, _ = w.Write([]byte(`{"id":"server","credential":"secret"}`))
	}))
	defer proxy.Close()
	path := filepath.Join(t.TempDir(), "agent.json")
	if e := Enroll(context.Background(), path, "http://127.0.0.1:1", proxy.URL, "token"); e != nil {
		t.Fatal(e)
	}
	c, e := Load(path)
	if e != nil || c.ProxyURL != proxy.URL || c.Credential != "secret" {
		t.Fatalf("unexpected configuration (%v)", e)
	}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer site.Close()
	if v := runCheck(context.Background(), CheckConfig{Name: "web", Kind: "http", Target: site.URL}); v.Status != "healthy" {
		t.Fatal(v)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(proxied) != 1 || proxied[0] != "http://127.0.0.1:1/api/agent/enroll" {
		t.Fatalf("proxy received %v", proxied)
	}
}
