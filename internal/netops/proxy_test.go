package netops

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	"github.com/bailicode/saber/internal/cli"
)

func TestProxyValidationAndSelfLoop(t *testing.T) {
	l, r, err := ValidateProxyAddresses("5555", ":5174")
	if err != nil || l != ":5555" || r != "localhost:5174" {
		t.Fatalf("ValidateProxyAddresses shorthand = (%q, %q, %v)", l, r, err)
	}

	loopCases := [][2]string{
		{":5555", ":5555"},
		{"5555", "5555"},
		{"0.0.0.0:5555", "127.0.0.1:5555"},
		{"[::]:5555", "[::1]:5555"},
		{"127.0.0.1:5555", "localhost:5555"},
	}
	for _, tc := range loopCases {
		_, _, lErr := ValidateProxyAddresses(tc[0], tc[1])
		if cli.ExitCode(lErr) != cli.ExitConflict {
			t.Fatalf("expected ExitConflict on self-loop %v, got code=%d (%v)", tc, cli.ExitCode(lErr), lErr)
		}
	}

	// CLI level checks
	_, _, code, _ := execRootArgs(t, nil, "proxy", "-l", ":5555")
	if code != cli.ExitUsage {
		t.Fatalf("missing -r code = %d, want %d", code, cli.ExitUsage)
	}
	_, _, code, _ = execRootArgs(t, nil, "proxy", "-l", ":5555", "-r", "127.0.0.1:5555")
	if code != cli.ExitConflict {
		t.Fatalf("CLI self-loop code = %d, want %d", code, cli.ExitConflict)
	}
}

func TestProxyHalfCloseLargePayloadAndStats(t *testing.T) {
	// Upstream reads until client EOF (requires proxy CloseWrite half-close!) and responds with SHA256 digest.
	upstreamLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("upstream Listen: %v", err)
	}
	defer upstreamLn.Close()

	go func() {
		for {
			conn, aErr := upstreamLn.Accept()
			if aErr != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				h := sha256.New()
				n, rErr := io.Copy(h, c)
				if rErr != nil {
					return
				}
				resp := fmt.Sprintf("ACK:%d:%s", n, hex.EncodeToString(h.Sum(nil)))
				_, _ = c.Write([]byte(resp))
			}(conn)
		}
	}()

	proxy, err := NewTCPProxy(ProxyOptions{
		ListenAddr:  "127.0.0.1:0",
		RemoteAddr:  upstreamLn.Addr().String(),
		DialTimeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewTCPProxy: %v", err)
	}
	proxyLn, err := proxy.Listen()
	if err != nil {
		t.Fatalf("proxy.Listen: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	serveDone := make(chan error, 1)
	go func() {
		serveDone <- proxy.Serve(ctx, proxyLn)
	}()

	// Send 200 KB (> 6 x 32KB sync.Pool buffers) and half-close client write stream
	payload := make([]byte, 200*1024)
	if _, err := rand.Read(payload); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	wantSum := sha256.Sum256(payload)
	wantResp := fmt.Sprintf("ACK:%d:%s", len(payload), hex.EncodeToString(wantSum[:]))

	clientConn, err := net.DialTimeout("tcp", proxy.ListenAddr(), 2*time.Second)
	if err != nil {
		t.Fatalf("Dial proxy: %v", err)
	}
	if _, err := clientConn.Write(payload); err != nil {
		t.Fatalf("client Write: %v", err)
	}
	if tcpClient, ok := clientConn.(*net.TCPConn); ok {
		if err := tcpClient.CloseWrite(); err != nil {
			t.Fatalf("client CloseWrite: %v", err)
		}
	}

	_ = clientConn.SetReadDeadline(time.Now().Add(3 * time.Second))
	gotBytes, err := io.ReadAll(clientConn)
	_ = clientConn.Close()
	if err != nil {
		t.Fatalf("client ReadAll after half-close: %v", err)
	}
	if string(gotBytes) != wantResp {
		t.Fatalf("half-close response = %q, want %q", string(gotBytes), wantResp)
	}

	cancel()
	if sErr := <-serveDone; sErr != nil {
		t.Fatalf("proxy.Serve returned error: %v", sErr)
	}

	stats := proxy.Stats()
	if stats.TotalConns != 1 || stats.BytesIn != int64(len(payload)) || stats.BytesOut != int64(len(wantResp)) {
		t.Fatalf("unexpected ProxyStats: %+v", stats)
	}

	// Test full Cobra `saber proxy --json` graceful context shutdown
	cmdCtx, cmdCancel := context.WithCancel(context.Background())
	root := cli.NewRootCmd()
	var outBuf, errBuf bytes.Buffer
	root.SetOut(&outBuf)
	root.SetErr(&errBuf)
	root.SetArgs([]string{"proxy", "-l", "127.0.0.1:0", "-r", upstreamLn.Addr().String(), "--json"})

	cmdDone := make(chan error, 1)
	go func() {
		cmdDone <- root.ExecuteContext(cmdCtx)
	}()
	time.Sleep(80 * time.Millisecond)
	cmdCancel()
	if cErr := <-cmdDone; cErr != nil {
		t.Fatalf("saber proxy --json failed: %v", cErr)
	}
	var jsonStats ProxyStats
	if uErr := json.Unmarshal(outBuf.Bytes(), &jsonStats); uErr != nil {
		t.Fatalf("invalid proxy JSON stats %q: %v", outBuf.String(), uErr)
	}
}

func TestProxyIdleTimeout(t *testing.T) {
	upstreamLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer upstreamLn.Close()

	go func() {
		for {
			c, aErr := upstreamLn.Accept()
			if aErr != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				_, _ = io.Copy(io.Discard, conn)
			}(c)
		}
	}()

	proxy, err := NewTCPProxy(ProxyOptions{
		ListenAddr:  "127.0.0.1:0",
		RemoteAddr:  upstreamLn.Addr().String(),
		IdleTimeout: 80 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewTCPProxy: %v", err)
	}
	ln, err := proxy.Listen()
	if err != nil {
		t.Fatalf("proxy.Listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = proxy.Serve(ctx, ln) }()

	c, err := net.DialTimeout("tcp", proxy.ListenAddr(), time.Second)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer c.Close()

	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 16)
	_, rErr := c.Read(buf)
	if rErr == nil {
		t.Fatal("expected idle connection to be closed by proxy idle-timeout")
	}
}
