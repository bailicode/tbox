package netops

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/bailicode/saber/internal/cli"
	"github.com/spf13/cobra"
)

const (
	defaultProxyDialTimeout = 5 * time.Second
	defaultProxyKeepAlive   = 30 * time.Second
	maxProxyAcceptDelay     = 1 * time.Second
	proxyRelayBufSize       = 32 * 1024
)

var proxyBufPool = sync.Pool{
	New: func() any {
		b := make([]byte, proxyRelayBufSize)
		return &b
	},
}

// ProxyOptions configures a TCPProxy instance.
type ProxyOptions struct {
	ListenAddr  string
	RemoteAddr  string
	DialTimeout time.Duration
	IdleTimeout time.Duration
	KeepAlive   time.Duration
	MaxConns    int
	GlobalOpts  *cli.GlobalOptions
	ErrWriter   io.Writer
}

// ProxyStats holds runtime connection and throughput counters for a TCPProxy.
type ProxyStats struct {
	Listen      string  `json:"listen"`
	Remote      string  `json:"remote"`
	ActiveConns int64   `json:"active_conns"`
	TotalConns  int64   `json:"total_conns"`
	BytesIn     int64   `json:"bytes_in"`
	BytesOut    int64   `json:"bytes_out"`
	DialErrors  int64   `json:"dial_errors"`
	DurationMs  float64 `json:"duration_ms,omitempty"`
}

// TCPProxy forwards bidirectional TCP traffic with half-close, buffer pooling, and graceful shutdown.
type TCPProxy struct {
	listenAddr  string
	remoteAddr  string
	dialTimeout time.Duration
	idleTimeout time.Duration
	keepAlive   time.Duration
	maxConns    int
	opts        *cli.GlobalOptions
	errW        io.Writer

	sem chan struct{}
	wg  sync.WaitGroup

	mu          sync.Mutex
	activeConns map[net.Conn]struct{}

	activeCount atomic.Int64
	totalConns  atomic.Int64
	bytesIn     atomic.Int64
	bytesOut    atomic.Int64
	dialErrors  atomic.Int64
}

// NewProxyCmd constructs the `saber proxy` command.
func NewProxyCmd(opts *cli.GlobalOptions) *cobra.Command {
	var (
		listenAddr  string
		remoteAddr  string
		dialTimeout time.Duration
		idleTimeout time.Duration
		maxConns    int
	)

	cmd := &cobra.Command{
		Use:   "proxy -l <listen> -r <remote>",
		Short: "Forward bidirectional TCP traffic with half-close and graceful shutdown",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(listenAddr) == "" {
				return cli.NewExitErrorf(cli.ExitUsage, "--listen (-l) is required")
			}
			if strings.TrimSpace(remoteAddr) == "" {
				return cli.NewExitErrorf(cli.ExitUsage, "--remote (-r) is required")
			}
			if dialTimeout <= 0 {
				return cli.NewExitErrorf(cli.ExitUsage, "--timeout must be greater than 0")
			}
			if idleTimeout < 0 {
				return cli.NewExitErrorf(cli.ExitUsage, "--idle-timeout cannot be negative")
			}
			if maxConns < 0 {
				return cli.NewExitErrorf(cli.ExitUsage, "--max-conns cannot be negative")
			}

			srv, err := NewTCPProxy(ProxyOptions{
				ListenAddr:  listenAddr,
				RemoteAddr:  remoteAddr,
				DialTimeout: dialTimeout,
				IdleTimeout: idleTimeout,
				MaxConns:    maxConns,
				GlobalOpts:  opts,
				ErrWriter:   cmd.ErrOrStderr(),
			})
			if err != nil {
				return err
			}

			ln, err := srv.Listen()
			if err != nil {
				if isAddressInUseError(err) {
					return cli.NewExitErrorf(cli.ExitConflict, "listen address %s is already in use: %v", srv.ListenAddr(), err)
				}
				return cli.NewExitErrorf(cli.ExitError, "failed to listen on %s: %v", srv.ListenAddr(), err)
			}

			if !opts.Quiet {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Proxying TCP %s -> %s (press Ctrl+C to stop)\n", srv.ListenAddr(), srv.RemoteAddr())
			}

			baseCtx := cmd.Context()
			if baseCtx == nil {
				baseCtx = context.Background()
			}
			ctx, stop := signal.NotifyContext(baseCtx, os.Interrupt, syscall.SIGTERM)
			defer stop()

			start := time.Now()
			serveErr := srv.Serve(ctx, ln)
			stats := srv.Stats()
			stats.DurationMs = roundDurMs(time.Since(start))

			out := cmd.OutOrStdout()
			if opts.JSON {
				if err := cli.WriteJSON(out, stats); err != nil {
					return err
				}
			} else if !opts.Quiet {
				_, _ = fmt.Fprintf(
					out,
					"Proxy stopped: conns=%d in=%s out=%s dial_errors=%d\n",
					stats.TotalConns,
					cli.FormatBytes(uint64(stats.BytesIn)),
					cli.FormatBytes(uint64(stats.BytesOut)),
					stats.DialErrors,
				)
			}

			if serveErr != nil {
				return cli.NewExitErrorf(cli.ExitError, "proxy stopped with error: %v", serveErr)
			}
			return nil
		},
	}

	f := cmd.Flags()
	f.StringVarP(&listenAddr, "listen", "l", "", "Local listen address (e.g. :5555, 5555, 127.0.0.1:5555)")
	f.StringVarP(&remoteAddr, "remote", "r", "", "Upstream target address (e.g. :5174, 5174, 10.0.0.2:8080)")
	f.DurationVarP(&dialTimeout, "timeout", "t", defaultProxyDialTimeout, "Upstream TCP dial timeout")
	f.DurationVar(&idleTimeout, "idle-timeout", 0, "Idle read/write timeout per connection (0 = unlimited)")
	f.IntVar(&maxConns, "max-conns", 0, "Maximum concurrent connections (0 = unlimited)")
	return cmd
}

// NormalizeProxyListenAddr validates and normalizes a listen address (`5555`, `:5555`, `host:port`).
func NormalizeProxyListenAddr(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", cli.NewExitErrorf(cli.ExitUsage, "listen address is empty")
	}
	if isDigitsOnly(s) {
		s = ":" + s
	}
	host, portStr, err := net.SplitHostPort(s)
	if err != nil {
		return "", cli.NewExitErrorf(cli.ExitUsage, "invalid listen address %q: %v", raw, err)
	}
	p, err := parseProxyPort(portStr, true)
	if err != nil {
		return "", cli.NewExitErrorf(cli.ExitUsage, "invalid listen address %q: %v", raw, err)
	}
	return net.JoinHostPort(host, strconv.Itoa(p)), nil
}

// NormalizeProxyRemoteAddr validates and normalizes an upstream target address.
// Bare port (`5174`) or empty host (`:5174`) resolves to `localhost:5174`.
func NormalizeProxyRemoteAddr(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", cli.NewExitErrorf(cli.ExitUsage, "remote address is empty")
	}
	if isDigitsOnly(s) {
		s = "localhost:" + s
	}
	host, portStr, err := net.SplitHostPort(s)
	if err != nil {
		return "", cli.NewExitErrorf(cli.ExitUsage, "invalid remote address %q: %v", raw, err)
	}
	p, err := parseProxyPort(portStr, false)
	if err != nil {
		return "", cli.NewExitErrorf(cli.ExitUsage, "invalid remote address %q: %v", raw, err)
	}
	if host == "" {
		host = "localhost"
	}
	return net.JoinHostPort(host, strconv.Itoa(p)), nil
}

// ValidateProxyAddresses normalizes listen and remote addresses and rejects self-forwarding loops with ExitConflict.
func ValidateProxyAddresses(listenAddr, remoteAddr string) (string, string, error) {
	normListen, err := NormalizeProxyListenAddr(listenAddr)
	if err != nil {
		return "", "", err
	}
	normRemote, err := NormalizeProxyRemoteAddr(remoteAddr)
	if err != nil {
		return "", "", err
	}

	lHost, lPort, _ := net.SplitHostPort(normListen)
	rHost, rPort, _ := net.SplitHostPort(normRemote)
	if lPort == rPort && lPort != "0" {
		if strings.EqualFold(lHost, rHost) ||
			(isProxyLoopbackHost(lHost) && isProxyLoopbackHost(rHost)) ||
			(isProxyWildcardHost(lHost) && isProxyLoopbackHost(rHost)) {
			return "", "", cli.NewExitErrorf(
				cli.ExitConflict,
				"self-loop detected: listen %s forwards to remote %s",
				normListen, normRemote,
			)
		}
	}
	return normListen, normRemote, nil
}

// NewTCPProxy creates a validated TCPProxy instance without starting network I/O.
func NewTCPProxy(opts ProxyOptions) (*TCPProxy, error) {
	normListen, normRemote, err := ValidateProxyAddresses(opts.ListenAddr, opts.RemoteAddr)
	if err != nil {
		return nil, err
	}
	if opts.DialTimeout <= 0 {
		opts.DialTimeout = defaultProxyDialTimeout
	}
	if opts.KeepAlive <= 0 {
		opts.KeepAlive = defaultProxyKeepAlive
	}
	if opts.IdleTimeout < 0 {
		return nil, cli.NewExitErrorf(cli.ExitUsage, "idle-timeout cannot be negative")
	}
	if opts.MaxConns < 0 {
		return nil, cli.NewExitErrorf(cli.ExitUsage, "max-conns cannot be negative")
	}

	errW := opts.ErrWriter
	if errW == nil {
		errW = io.Discard
	}

	p := &TCPProxy{
		listenAddr:  normListen,
		remoteAddr:  normRemote,
		dialTimeout: opts.DialTimeout,
		idleTimeout: opts.IdleTimeout,
		keepAlive:   opts.KeepAlive,
		maxConns:    opts.MaxConns,
		opts:        opts.GlobalOpts,
		errW:        errW,
		activeConns: make(map[net.Conn]struct{}),
	}
	if opts.MaxConns > 0 {
		p.sem = make(chan struct{}, opts.MaxConns)
	}
	return p, nil
}

// Listen binds the TCP listener synchronously.
func (p *TCPProxy) Listen() (net.Listener, error) {
	lc := net.ListenConfig{KeepAlive: p.keepAlive}
	ln, err := lc.Listen(context.Background(), "tcp", p.listenAddr)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	p.listenAddr = ln.Addr().String()
	p.mu.Unlock()
	return ln, nil
}

// ListenAddr returns the normalized or bound listen address.
func (p *TCPProxy) ListenAddr() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.listenAddr
}

// RemoteAddr returns the normalized upstream target address.
func (p *TCPProxy) RemoteAddr() string {
	return p.remoteAddr
}

// Stats returns an atomic snapshot of runtime proxy metrics.
func (p *TCPProxy) Stats() ProxyStats {
	return ProxyStats{
		Listen:      p.ListenAddr(),
		Remote:      p.remoteAddr,
		ActiveConns: p.activeCount.Load(),
		TotalConns:  p.totalConns.Load(),
		BytesIn:     p.bytesIn.Load(),
		BytesOut:    p.bytesOut.Load(),
		DialErrors:  p.dialErrors.Load(),
	}
}

// Serve accepts incoming connections and relays traffic until ctx is canceled or ln fails permanently.
func (p *TCPProxy) Serve(ctx context.Context, ln net.Listener) error {
	if ctx == nil {
		ctx = context.Background()
	}

	stopDone := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = ln.Close()
			p.closeAllActiveConns()
		case <-stopDone:
		}
	}()

	defer func() {
		close(stopDone)
		_ = ln.Close()
		if ctx.Err() != nil {
			p.closeAllActiveConns()
		}
		p.wg.Wait()
	}()

	var tempDelay time.Duration
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			if isTransientProxyAcceptErr(err) {
				if tempDelay == 0 {
					tempDelay = 5 * time.Millisecond
				} else {
					tempDelay *= 2
				}
				if tempDelay > maxProxyAcceptDelay {
					tempDelay = maxProxyAcceptDelay
				}
				p.debugf("transient accept error (retrying in %v): %v", tempDelay, err)
				timer := time.NewTimer(tempDelay)
				select {
				case <-ctx.Done():
					timer.Stop()
					return nil
				case <-timer.C:
				}
				continue
			}
			return err
		}

		tempDelay = 0
		p.wg.Add(1)
		go p.handleConn(ctx, conn)
	}
}

func (p *TCPProxy) handleConn(ctx context.Context, client net.Conn) {
	defer p.wg.Done()
	defer client.Close()

	if p.sem != nil {
		select {
		case p.sem <- struct{}{}:
			defer func() { <-p.sem }()
		default:
			p.debugf("max-conns (%d) reached, dropping %s", p.maxConns, client.RemoteAddr())
			return
		}
	}

	p.totalConns.Add(1)
	p.activeCount.Add(1)
	defer p.activeCount.Add(-1)

	p.trackConn(client)
	defer p.untrackConn(client)

	dialer := net.Dialer{
		Timeout:   p.dialTimeout,
		KeepAlive: p.keepAlive,
	}
	upstream, err := dialer.DialContext(ctx, "tcp", p.remoteAddr)
	if err != nil {
		p.dialErrors.Add(1)
		if !errors.Is(err, context.Canceled) {
			p.debugf("upstream dial %s failed: %v", p.remoteAddr, err)
		}
		return
	}
	defer upstream.Close()

	p.trackConn(upstream)
	defer p.untrackConn(upstream)

	p.debugf("tunnel opened: %s -> %s", client.RemoteAddr(), p.remoteAddr)

	done := make(chan struct{})
	go func() {
		defer close(done)
		if rErr := p.relay(upstream, client, &p.bytesIn); rErr == nil {
			halfCloseWrite(upstream)
		} else {
			if !isBenignProxyNetErr(rErr) {
				p.debugf("client->upstream relay error: %v", rErr)
			}
			_ = client.Close()
			_ = upstream.Close()
		}
	}()

	if rErr := p.relay(client, upstream, &p.bytesOut); rErr == nil {
		halfCloseWrite(client)
	} else {
		if !isBenignProxyNetErr(rErr) {
			p.debugf("upstream->client relay error: %v", rErr)
		}
		_ = client.Close()
		_ = upstream.Close()
	}
	<-done
}

func (p *TCPProxy) relay(dst, src net.Conn, counter *atomic.Int64) error {
	bufPtr := proxyBufPool.Get().(*[]byte)
	buf := *bufPtr
	defer proxyBufPool.Put(bufPtr)

	for {
		if p.idleTimeout > 0 {
			_ = src.SetReadDeadline(time.Now().Add(p.idleTimeout))
		}
		n, readErr := src.Read(buf)
		if n > 0 {
			if p.idleTimeout > 0 {
				_ = dst.SetWriteDeadline(time.Now().Add(p.idleTimeout))
			}
			written := 0
			for written < n {
				nw, writeErr := dst.Write(buf[written:n])
				if nw > 0 {
					written += nw
					counter.Add(int64(nw))
				}
				if writeErr != nil {
					return writeErr
				}
				if nw == 0 {
					return io.ErrShortWrite
				}
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return nil
			}
			return readErr
		}
	}
}

func (p *TCPProxy) trackConn(c net.Conn) {
	p.mu.Lock()
	p.activeConns[c] = struct{}{}
	p.mu.Unlock()
}

func (p *TCPProxy) untrackConn(c net.Conn) {
	p.mu.Lock()
	delete(p.activeConns, c)
	p.mu.Unlock()
}

func (p *TCPProxy) closeAllActiveConns() {
	p.mu.Lock()
	conns := make([]net.Conn, 0, len(p.activeConns))
	for c := range p.activeConns {
		conns = append(conns, c)
	}
	p.mu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}
}

func (p *TCPProxy) debugf(format string, args ...any) {
	if p.opts != nil {
		p.opts.Debugf(p.errW, format, args...)
	}
}

func halfCloseWrite(c net.Conn) {
	type writeCloser interface {
		CloseWrite() error
	}
	if wc, ok := c.(writeCloser); ok {
		_ = wc.CloseWrite()
		return
	}
	_ = c.Close()
}

func isDigitsOnly(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func parseProxyPort(s string, allowZero bool) (int, error) {
	p, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("invalid port %q", s)
	}
	minPort := 1
	if allowZero {
		minPort = 0
	}
	if p < minPort || p > 65535 {
		return 0, fmt.Errorf("port %d out of range (%d..65535)", p, minPort)
	}
	return p, nil
}

func isProxyWildcardHost(h string) bool {
	lower := strings.ToLower(h)
	return lower == "" || lower == "0.0.0.0" || lower == "::"
}

func isProxyLoopbackHost(h string) bool {
	lower := strings.ToLower(h)
	return lower == "localhost" || lower == "127.0.0.1" || lower == "::1"
}

func isTransientProxyAcceptErr(err error) bool {
	if errors.Is(err, syscall.EMFILE) || errors.Is(err, syscall.ENFILE) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

func isBenignProxyNetErr(err error) bool {
	if err == nil || errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) || errors.Is(err, context.Canceled) {
		return true
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "use of closed network connection") ||
		strings.Contains(lower, "connection reset by peer") ||
		strings.Contains(lower, "forcibly closed by the remote host")
}

func isAddressInUseError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, syscall.EADDRINUSE) {
		return true
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "address already in use") ||
		strings.Contains(lower, "only one usage of each socket address")
}
