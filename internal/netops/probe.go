package netops

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/bailicode/saber/internal/cli"
	"github.com/spf13/cobra"
)

// NewProbeCmd constructs the `saber probe` parent command with `tcp`, `http`, `tls`, and `dns` subcommands.
func NewProbeCmd(opts *cli.GlobalOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "probe",
		Short: "Run TCP, HTTP, TLS certificate, and DNS connectivity diagnostics",
	}
	cmd.AddCommand(
		newProbeTCPCmd(opts),
		newProbeHTTPCmd(opts),
		newProbeTLSCmd(opts),
		newProbeDNSCmd(opts),
	)
	return cmd
}

// TCPAttemptResult records a single TCP handshake attempt.
type TCPAttemptResult struct {
	Seq       int     `json:"seq"`
	Success   bool    `json:"success"`
	LatencyMs float64 `json:"latency_ms"`
	Error     string  `json:"error,omitempty"`
}

// TCPProbeReport summarizes a `saber probe tcp` run.
type TCPProbeReport struct {
	Target      string             `json:"target"`
	Sent        int                `json:"sent"`
	Succeeded   int                `json:"succeeded"`
	Failed      int                `json:"failed"`
	LossPercent float64            `json:"loss_percent"`
	MinMs       float64            `json:"min_ms"`
	AvgMs       float64            `json:"avg_ms"`
	MaxMs       float64            `json:"max_ms"`
	Attempts    []TCPAttemptResult `json:"attempts"`
}

func newProbeTCPCmd(opts *cli.GlobalOptions) *cobra.Command {
	var (
		count    int
		interval time.Duration
		timeout  time.Duration
	)

	cmd := &cobra.Command{
		Use:     "tcp <host:port>",
		Aliases: []string{"tcping"},
		Short:   "Measure TCP handshake latency and packet/connection loss",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			target, err := validateHostPortTarget(args[0])
			if err != nil {
				return err
			}
			if count <= 0 {
				return cli.NewExitErrorf(cli.ExitUsage, "--count must be at least 1")
			}
			if timeout <= 0 {
				return cli.NewExitErrorf(cli.ExitUsage, "--timeout must be greater than 0")
			}
			if interval < 0 {
				return cli.NewExitErrorf(cli.ExitUsage, "--interval cannot be negative")
			}

			baseCtx := cmd.Context()
			if baseCtx == nil {
				baseCtx = context.Background()
			}
			ctx, stop := signal.NotifyContext(baseCtx, os.Interrupt, syscall.SIGTERM)
			defer stop()

			out := cmd.OutOrStdout()
			attempts := make([]TCPAttemptResult, 0, count)
			var (
				succeeded int
				failed    int
				minMs     float64
				maxMs     float64
				sumMs     float64
			)

			for i := 1; i <= count; i++ {
				if i > 1 && interval > 0 {
					timer := time.NewTimer(interval)
					select {
					case <-ctx.Done():
						timer.Stop()
						goto summarize
					case <-timer.C:
					}
				}
				if ctx.Err() != nil {
					break
				}

				start := time.Now()
				dialer := net.Dialer{Timeout: timeout}
				conn, dialErr := dialer.DialContext(ctx, "tcp", target)
				latMs := float64(time.Since(start).Microseconds()) / 1000.0
				if conn != nil {
					_ = conn.Close()
				}

				if dialErr == nil {
					succeeded++
					if succeeded == 1 || latMs < minMs {
						minMs = latMs
					}
					if succeeded == 1 || latMs > maxMs {
						maxMs = latMs
					}
					sumMs += latMs
					attempts = append(attempts, TCPAttemptResult{
						Seq:       i,
						Success:   true,
						LatencyMs: roundMs(latMs),
					})
					if !opts.JSON && !opts.Quiet {
						_, _ = fmt.Fprintf(out, "seq=%d target=%s status=ok latency=%.2fms\n", i, target, latMs)
					}
				} else {
					if ctx.Err() != nil && len(attempts) > 0 {
						break
					}
					failed++
					attempts = append(attempts, TCPAttemptResult{
						Seq:       i,
						Success:   false,
						LatencyMs: roundMs(latMs),
						Error:     dialErr.Error(),
					})
					if !opts.JSON && !opts.Quiet {
						_, _ = fmt.Fprintf(out, "seq=%d target=%s status=fail latency=%.2fms err=%s\n", i, target, latMs, dialErr.Error())
					}
				}
			}

		summarize:
			sent := len(attempts)
			var lossPct, avgMs float64
			if sent > 0 {
				lossPct = float64(failed) * 100.0 / float64(sent)
			}
			if succeeded > 0 {
				avgMs = sumMs / float64(succeeded)
			}

			report := TCPProbeReport{
				Target:      target,
				Sent:        sent,
				Succeeded:   succeeded,
				Failed:      failed,
				LossPercent: math.Round(lossPct*10) / 10,
				MinMs:       roundMs(minMs),
				AvgMs:       roundMs(avgMs),
				MaxMs:       roundMs(maxMs),
				Attempts:    attempts,
			}

			if opts.JSON {
				if err := cli.WriteJSON(out, report); err != nil {
					return err
				}
			} else if !opts.Quiet {
				_, _ = fmt.Fprintf(
					out,
					"summary target=%s sent=%d ok=%d fail=%d loss=%.1f%% min=%.2fms avg=%.2fms max=%.2fms\n",
					report.Target, report.Sent, report.Succeeded, report.Failed,
					report.LossPercent, report.MinMs, report.AvgMs, report.MaxMs,
				)
			}

			if succeeded == 0 {
				return cli.NewExitErrorf(cli.ExitError, "100%% TCP probe loss to %s (%d/%d failed)", target, failed, sent)
			}
			return nil
		},
	}

	f := cmd.Flags()
	f.IntVarP(&count, "count", "c", 4, "Number of probe attempts")
	f.DurationVarP(&interval, "interval", "i", 500*time.Millisecond, "Interval between probe attempts")
	f.DurationVarP(&timeout, "timeout", "t", 3*time.Second, "Per-attempt connection timeout")
	return cmd
}

// HTTPProbeReport holds `httptrace` phase timings and response metadata.
type HTTPProbeReport struct {
	URL           string   `json:"url"`
	FinalURL      string   `json:"final_url"`
	Method        string   `json:"method"`
	StatusCode    int      `json:"status_code"`
	Status        string   `json:"status"`
	Proto         string   `json:"proto"`
	RemoteAddr    string   `json:"remote_addr,omitempty"`
	Redirects     int      `json:"redirects"`
	RedirectChain []string `json:"redirect_chain,omitempty"`
	DNSMs         float64  `json:"dns_ms"`
	TCPMs         float64  `json:"tcp_ms"`
	TLSMs         float64  `json:"tls_ms"`
	TTFBMs        float64  `json:"ttfb_ms"`
	TotalMs       float64  `json:"total_ms"`
}

func newProbeHTTPCmd(opts *cli.GlobalOptions) *cobra.Command {
	var (
		method       string
		headers      []string
		timeout      time.Duration
		expectStatus int
		insecure     bool
	)

	cmd := &cobra.Command{
		Use:   "http <url>",
		Short: "Measure HTTP/HTTPS DNS, TCP, TLS, TTFB, and total request latency",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rawURL := strings.TrimSpace(args[0])
			parsedURL, err := url.Parse(rawURL)
			if err != nil || parsedURL.Host == "" || (parsedURL.Scheme != "http" && parsedURL.Scheme != "https") {
				return cli.NewExitErrorf(cli.ExitUsage, "invalid HTTP URL %q (expected http:// or https://)", args[0])
			}
			if timeout <= 0 {
				return cli.NewExitErrorf(cli.ExitUsage, "--timeout must be greater than 0")
			}
			if expectStatus < 0 || (expectStatus > 0 && (expectStatus < 100 || expectStatus > 599)) {
				return cli.NewExitErrorf(cli.ExitUsage, "--expect-status must be between 100 and 599")
			}

			parsedHeaders := make(http.Header)
			for _, h := range headers {
				colon := strings.IndexByte(h, ':')
				if colon <= 0 {
					return cli.NewExitErrorf(cli.ExitUsage, "invalid header %q (expected 'Key: Value')", h)
				}
				k := strings.TrimSpace(h[:colon])
				v := strings.TrimSpace(h[colon+1:])
				if k == "" {
					return cli.NewExitErrorf(cli.ExitUsage, "invalid header %q: empty header name", h)
				}
				parsedHeaders.Add(k, v)
			}

			m := strings.ToUpper(strings.TrimSpace(method))
			if m == "" {
				m = http.MethodGet
			}

			report, err := runHTTPProbe(cmd.Context(), rawURL, m, parsedHeaders, timeout, insecure)
			if err != nil {
				return cli.NewExitErrorf(cli.ExitError, "HTTP probe failed: %v", err)
			}

			out := cmd.OutOrStdout()
			if opts.JSON {
				if err := cli.WriteJSON(out, report); err != nil {
					return err
				}
			} else if !opts.Quiet {
				tbl := cli.NewTable("METRIC", "VALUE")
				tbl.AddRow("URL", report.URL)
				if report.FinalURL != "" && report.FinalURL != report.URL {
					tbl.AddRow("Final URL", report.FinalURL)
				}
				tbl.AddRow("Method", report.Method)
				tbl.AddRow("Status", report.Status)
				tbl.AddRow("Protocol", report.Proto)
				if report.RemoteAddr != "" {
					tbl.AddRow("Remote Addr", report.RemoteAddr)
				}
				tbl.AddRow("Redirects", strconv.Itoa(report.Redirects))
				tbl.AddRow("DNS Lookup", fmt.Sprintf("%.2f ms", report.DNSMs))
				tbl.AddRow("TCP Connect", fmt.Sprintf("%.2f ms", report.TCPMs))
				tbl.AddRow("TLS Handshake", fmt.Sprintf("%.2f ms", report.TLSMs))
				tbl.AddRow("TTFB", fmt.Sprintf("%.2f ms", report.TTFBMs))
				tbl.AddRow("Total", fmt.Sprintf("%.2f ms", report.TotalMs))
				if err := tbl.Render(out); err != nil {
					return err
				}
			}

			if expectStatus > 0 && report.StatusCode != expectStatus {
				return cli.NewExitErrorf(cli.ExitError, "unexpected HTTP status %d (expected %d)", report.StatusCode, expectStatus)
			}
			return nil
		},
	}

	f := cmd.Flags()
	f.StringVarP(&method, "method", "X", http.MethodGet, "HTTP request method")
	f.StringArrayVarP(&headers, "header", "H", nil, "Custom HTTP header ('Key: Value', repeatable)")
	f.DurationVarP(&timeout, "timeout", "t", 10*time.Second, "Request timeout")
	f.IntVar(&expectStatus, "expect-status", 0, "Assert expected HTTP status code (exits 1 on mismatch)")
	f.BoolVarP(&insecure, "insecure", "k", false, "Skip TLS certificate verification")
	return cmd
}

func runHTTPProbe(parentCtx context.Context, rawURL, method string, headers http.Header, timeout time.Duration, insecure bool) (*HTTPProbeReport, error) {
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	ctx, cancel := context.WithTimeout(parentCtx, timeout)
	defer cancel()

	var (
		mu            sync.Mutex
		dnsStart      time.Time
		dnsDur        time.Duration
		connectStarts = make(map[string]time.Time)
		tcpDur        time.Duration
		tlsStart      time.Time
		tlsDur        time.Duration
		ttfbStart     time.Time
		ttfbDur       time.Duration
		remoteAddr    string
		redirectChain []string
	)

	trace := &httptrace.ClientTrace{
		DNSStart: func(_ httptrace.DNSStartInfo) {
			mu.Lock()
			dnsStart = time.Now()
			mu.Unlock()
		},
		DNSDone: func(_ httptrace.DNSDoneInfo) {
			mu.Lock()
			if !dnsStart.IsZero() {
				dnsDur += time.Since(dnsStart)
				dnsStart = time.Time{}
			}
			mu.Unlock()
		},
		ConnectStart: func(network, addr string) {
			mu.Lock()
			connectStarts[network+"|"+addr] = time.Now()
			mu.Unlock()
		},
		ConnectDone: func(network, addr string, err error) {
			mu.Lock()
			key := network + "|" + addr
			if st, ok := connectStarts[key]; ok {
				if err == nil {
					tcpDur += time.Since(st)
				}
				delete(connectStarts, key)
			}
			mu.Unlock()
		},
		TLSHandshakeStart: func() {
			mu.Lock()
			tlsStart = time.Now()
			mu.Unlock()
		},
		TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
			mu.Lock()
			if !tlsStart.IsZero() {
				if err == nil {
					tlsDur += time.Since(tlsStart)
				}
				tlsStart = time.Time{}
			}
			mu.Unlock()
		},
		GotConn: func(info httptrace.GotConnInfo) {
			mu.Lock()
			ttfbStart = time.Now()
			if info.Conn != nil && info.Conn.RemoteAddr() != nil {
				remoteAddr = info.Conn.RemoteAddr().String()
			}
			mu.Unlock()
		},
		WroteRequest: func(_ httptrace.WroteRequestInfo) {
			mu.Lock()
			ttfbStart = time.Now()
			mu.Unlock()
		},
		GotFirstResponseByte: func() {
			mu.Lock()
			if !ttfbStart.IsZero() {
				ttfbDur = time.Since(ttfbStart)
			}
			mu.Unlock()
		},
	}

	transport := &http.Transport{
		Proxy:             http.ProxyFromEnvironment,
		DisableKeepAlives: true,
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: insecure,
		},
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			mu.Lock()
			redirectChain = append(redirectChain, req.URL.String())
			mu.Unlock()
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			return nil
		},
	}

	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), method, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "saber-cli/2.0")
	for k, vals := range headers {
		req.Header.Del(k)
		for _, v := range vals {
			req.Header.Add(k, v)
		}
	}

	totalStart := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
	_ = resp.Body.Close()
	totalDur := time.Since(totalStart)

	mu.Lock()
	defer mu.Unlock()

	finalURL := rawURL
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}

	return &HTTPProbeReport{
		URL:           rawURL,
		FinalURL:      finalURL,
		Method:        method,
		StatusCode:    resp.StatusCode,
		Status:        resp.Status,
		Proto:         resp.Proto,
		RemoteAddr:    remoteAddr,
		Redirects:     len(redirectChain),
		RedirectChain: redirectChain,
		DNSMs:         roundDurMs(dnsDur),
		TCPMs:         roundDurMs(tcpDur),
		TLSMs:         roundDurMs(tlsDur),
		TTFBMs:        roundDurMs(ttfbDur),
		TotalMs:       roundDurMs(totalDur),
	}, nil
}

// TLSProbeReport summarizes a remote X.509 certificate and TLS session parameters.
type TLSProbeReport struct {
	Target        string   `json:"target"`
	ServerName    string   `json:"server_name"`
	TLSVersion    string   `json:"tls_version"`
	CipherSuite   string   `json:"cipher_suite"`
	Subject       string   `json:"subject"`
	Issuer        string   `json:"issuer"`
	SANs          []string `json:"sans"`
	NotBefore     string   `json:"not_before"`
	NotAfter      string   `json:"not_after"`
	DaysRemaining int      `json:"days_remaining"`
	Expired       bool     `json:"expired"`
	Verified      bool     `json:"verified"`
	VerifyError   string   `json:"verify_error,omitempty"`
	HandshakeMs   float64  `json:"handshake_ms"`
}

func newProbeTLSCmd(opts *cli.GlobalOptions) *cobra.Command {
	var (
		warnDays   int
		timeout    time.Duration
		serverName string
		insecure   bool
	)

	cmd := &cobra.Command{
		Use:   "tls <host[:port]>",
		Short: "Inspect remote TLS certificate chain, SANs, cipher suite, and expiry window",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			host, targetAddr, err := normalizeTLSTarget(args[0])
			if err != nil {
				return err
			}
			if warnDays < 0 {
				return cli.NewExitErrorf(cli.ExitUsage, "--warn-days cannot be negative")
			}
			if timeout <= 0 {
				return cli.NewExitErrorf(cli.ExitUsage, "--timeout must be greater than 0")
			}

			sni := strings.TrimSpace(serverName)
			if sni == "" {
				sni = host
			}

			report, err := inspectTLS(cmd.Context(), targetAddr, sni, timeout, nil)
			if err != nil {
				return cli.NewExitErrorf(cli.ExitError, "TLS probe to %s failed: %v", targetAddr, err)
			}

			out := cmd.OutOrStdout()
			if opts.JSON {
				if err := cli.WriteJSON(out, report); err != nil {
					return err
				}
			} else if !opts.Quiet {
				sansStr := "-"
				if len(report.SANs) > 0 {
					sansStr = strings.Join(report.SANs, ", ")
				}
				verifiedStr := "true"
				if !report.Verified {
					if report.VerifyError != "" {
						verifiedStr = "false (" + report.VerifyError + ")"
					} else {
						verifiedStr = "false"
					}
				}
				tbl := cli.NewTable("FIELD", "VALUE")
				tbl.AddRow("Target", report.Target)
				tbl.AddRow("ServerName (SNI)", report.ServerName)
				tbl.AddRow("Subject", report.Subject)
				tbl.AddRow("SANs", sansStr)
				tbl.AddRow("Issuer", report.Issuer)
				tbl.AddRow("TLS Version", report.TLSVersion)
				tbl.AddRow("Cipher Suite", report.CipherSuite)
				tbl.AddRow("NotBefore", report.NotBefore)
				tbl.AddRow("NotAfter", report.NotAfter)
				tbl.AddRow("DaysRemaining", strconv.Itoa(report.DaysRemaining))
				tbl.AddRow("Verified", verifiedStr)
				tbl.AddRow("Handshake", fmt.Sprintf("%.2f ms", report.HandshakeMs))
				if err := tbl.Render(out); err != nil {
					return err
				}
			}

			if report.Expired {
				return cli.NewExitErrorf(cli.ExitError, "certificate for %s expired on %s (%d days remaining)", sni, report.NotAfter, report.DaysRemaining)
			}
			if !insecure && !report.Verified {
				return cli.NewExitErrorf(cli.ExitError, "certificate verification failed for %s: %s", sni, report.VerifyError)
			}
			if report.DaysRemaining < warnDays {
				return cli.NewExitErrorf(
					cli.ExitError,
					"certificate for %s expires in %d day(s), below --warn-days=%d threshold",
					sni, report.DaysRemaining, warnDays,
				)
			}
			return nil
		},
	}

	f := cmd.Flags()
	f.IntVar(&warnDays, "warn-days", 30, "Exit with code 1 if certificate expires within N days")
	f.DurationVarP(&timeout, "timeout", "t", 10*time.Second, "Connection and handshake timeout")
	f.StringVar(&serverName, "servername", "", "Override TLS SNI ServerName")
	f.BoolVarP(&insecure, "insecure", "k", false, "Allow untrusted/self-signed CA while still checking expiry")
	return cmd
}

func normalizeTLSTarget(raw string) (string, string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", cli.NewExitErrorf(cli.ExitUsage, "empty TLS target")
	}
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil || u.Host == "" {
			return "", "", cli.NewExitErrorf(cli.ExitUsage, "invalid TLS target %q", raw)
		}
		s = u.Host
	}

	// Bare IPv6 address without brackets (e.g. "::1")
	if addr, err := netip.ParseAddr(s); err == nil && addr.Is6() {
		return addr.String(), net.JoinHostPort(addr.String(), "443"), nil
	}
	// Bracketed IPv6 without port (e.g. "[::1]")
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		inner := s[1 : len(s)-1]
		if inner == "" {
			return "", "", cli.NewExitErrorf(cli.ExitUsage, "invalid TLS target %q", raw)
		}
		return inner, net.JoinHostPort(inner, "443"), nil
	}

	if strings.Contains(s, ":") {
		host, portStr, err := net.SplitHostPort(s)
		if err != nil || host == "" {
			return "", "", cli.NewExitErrorf(cli.ExitUsage, "invalid TLS target %q", raw)
		}
		p, err := strconv.Atoi(portStr)
		if err != nil || p < 1 || p > 65535 {
			return "", "", cli.NewExitErrorf(cli.ExitUsage, "invalid TLS port %q", portStr)
		}
		return host, net.JoinHostPort(host, strconv.Itoa(p)), nil
	}

	return s, net.JoinHostPort(s, "443"), nil
}

func inspectTLS(parentCtx context.Context, targetAddr, serverName string, timeout time.Duration, customRoots *x509.CertPool) (*TLSProbeReport, error) {
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	ctx, cancel := context.WithTimeout(parentCtx, timeout)
	defer cancel()

	dialer := &net.Dialer{Timeout: timeout}
	start := time.Now()
	rawConn, err := dialer.DialContext(ctx, "tcp", targetAddr)
	if err != nil {
		return nil, err
	}
	defer rawConn.Close()

	_ = rawConn.SetDeadline(time.Now().Add(timeout))
	tlsConn := tls.Client(rawConn, &tls.Config{
		ServerName:         serverName,
		InsecureSkipVerify: true, // Verified explicitly below so expired/self-signed certs still report full metadata
	})
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		return nil, err
	}
	defer tlsConn.Close()
	hsMs := roundDurMs(time.Since(start))

	state := tlsConn.ConnectionState()
	if len(state.PeerCertificates) == 0 {
		return nil, errors.New("peer presented no certificates")
	}
	leaf := state.PeerCertificates[0]
	now := time.Now()

	intermediates := x509.NewCertPool()
	for _, ic := range state.PeerCertificates[1:] {
		intermediates.AddCert(ic)
	}
	verifyOpts := x509.VerifyOptions{
		DNSName:       serverName,
		Intermediates: intermediates,
		Roots:         customRoots,
		CurrentTime:   now,
	}
	_, verifyErr := leaf.Verify(verifyOpts)

	var sans []string
	seenSAN := make(map[string]struct{})
	for _, d := range leaf.DNSNames {
		if _, ok := seenSAN[d]; !ok {
			seenSAN[d] = struct{}{}
			sans = append(sans, d)
		}
	}
	for _, ip := range leaf.IPAddresses {
		s := ip.String()
		if _, ok := seenSAN[s]; !ok {
			seenSAN[s] = struct{}{}
			sans = append(sans, s)
		}
	}
	if sans == nil {
		sans = []string{}
	}

	remainingHours := leaf.NotAfter.Sub(now).Hours()
	daysRemaining := int(math.Floor(remainingHours / 24.0))
	expired := now.After(leaf.NotAfter) || now.Before(leaf.NotBefore)

	var verifyErrStr string
	if verifyErr != nil {
		verifyErrStr = verifyErr.Error()
	}

	return &TLSProbeReport{
		Target:        targetAddr,
		ServerName:    serverName,
		TLSVersion:    tlsVersionName(state.Version),
		CipherSuite:   tls.CipherSuiteName(state.CipherSuite),
		Subject:       leaf.Subject.String(),
		Issuer:        leaf.Issuer.String(),
		SANs:          sans,
		NotBefore:     leaf.NotBefore.UTC().Format(time.RFC3339),
		NotAfter:      leaf.NotAfter.UTC().Format(time.RFC3339),
		DaysRemaining: daysRemaining,
		Expired:       expired,
		Verified:      verifyErr == nil,
		VerifyError:   verifyErrStr,
		HandshakeMs:   hsMs,
	}, nil
}

func tlsVersionName(v uint16) string {
	switch v {
	case tls.VersionTLS13:
		return "TLS 1.3"
	case tls.VersionTLS12:
		return "TLS 1.2"
	case tls.VersionTLS11:
		return "TLS 1.1"
	case tls.VersionTLS10:
		return "TLS 1.0"
	default:
		return fmt.Sprintf("0x%04x", v)
	}
}

// DNSRecordEntry represents a single resolved DNS record.
type DNSRecordEntry struct {
	Type       string  `json:"type"`
	Value      string  `json:"value"`
	TTL        uint32  `json:"ttl,omitempty"`
	DurationMs float64 `json:"duration_ms"`
}

// DNSProbeReport summarizes a `saber probe dns` lookup.
type DNSProbeReport struct {
	Domain  string           `json:"domain"`
	Server  string           `json:"server"`
	TotalMs float64          `json:"total_ms"`
	Records []DNSRecordEntry `json:"records"`
}

var supportedDNSTypes = []string{"A", "AAAA", "CNAME", "MX", "TXT", "NS"}

func newProbeDNSCmd(opts *cli.GlobalOptions) *cobra.Command {
	var (
		typeFilter string
		server     string
		timeout    time.Duration
	)

	cmd := &cobra.Command{
		Use:   "dns <domain>",
		Short: "Query A, AAAA, CNAME, MX, TXT, and NS records with lookup timing",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			domain := strings.TrimSpace(args[0])
			domain = strings.TrimSuffix(domain, ".")
			if domain == "" || strings.ContainsAny(domain, " \t/\\:") {
				return cli.NewExitErrorf(cli.ExitUsage, "invalid domain %q", args[0])
			}
			if timeout <= 0 {
				return cli.NewExitErrorf(cli.ExitUsage, "--timeout must be greater than 0")
			}

			qtypes, err := parseDNSTypeFilter(typeFilter)
			if err != nil {
				return err
			}

			var normServer string
			if strings.TrimSpace(server) != "" {
				normServer, err = normalizeDNSServer(server)
				if err != nil {
					return err
				}
			}

			start := time.Now()
			perType := make([][]DNSRecordEntry, len(qtypes))
			perErr := make([]error, len(qtypes))
			var wg sync.WaitGroup
			for i, qt := range qtypes {
				wg.Add(1)
				go func(idx int, recordType string) {
					defer wg.Done()
					if normServer != "" {
						perType[idx], perErr[idx] = queryDNSWire(cmd.Context(), normServer, domain, recordType, timeout)
					} else {
						perType[idx], perErr[idx] = queryDNSSystem(cmd.Context(), domain, recordType, timeout)
					}
				}(i, qt)
			}
			wg.Wait()

			var records []DNSRecordEntry
			for i, qt := range qtypes {
				if perErr[i] != nil {
					opts.Debugf(cmd.ErrOrStderr(), "DNS %s query for %s: %v", qt, domain, perErr[i])
					continue
				}
				records = append(records, perType[i]...)
			}
			totalMs := roundDurMs(time.Since(start))

			serverLabel := "system"
			if normServer != "" {
				serverLabel = normServer
			}
			if records == nil {
				records = []DNSRecordEntry{}
			}
			report := DNSProbeReport{
				Domain:  domain,
				Server:  serverLabel,
				TotalMs: totalMs,
				Records: records,
			}

			out := cmd.OutOrStdout()
			if opts.JSON {
				if err := cli.WriteJSON(out, report); err != nil {
					return err
				}
			} else if !opts.Quiet {
				if len(records) > 0 {
					tbl := cli.NewTable("TYPE", "VALUE", "DURATION")
					for _, r := range records {
						tbl.AddRow(r.Type, r.Value, fmt.Sprintf("%.2f ms", r.DurationMs))
					}
					if err := tbl.Render(out); err != nil {
						return err
					}
				}
			}

			if len(records) == 0 {
				return cli.NewExitErrorf(cli.ExitError, "no DNS records found for %s (server: %s)", domain, serverLabel)
			}
			return nil
		},
	}

	f := cmd.Flags()
	f.StringVar(&typeFilter, "type", "", "Comma-separated record types (A,AAAA,CNAME,MX,TXT,NS)")
	f.StringVar(&server, "server", "", "Custom DNS resolver address (host[:53])")
	f.DurationVarP(&timeout, "timeout", "t", 5*time.Second, "Per-type DNS query timeout")
	return cmd
}

func parseDNSTypeFilter(raw string) ([]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		out := make([]string, len(supportedDNSTypes))
		copy(out, supportedDNSTypes)
		return out, nil
	}

	valid := make(map[string]struct{}, len(supportedDNSTypes))
	for _, t := range supportedDNSTypes {
		valid[t] = struct{}{}
	}

	seen := make(map[string]struct{})
	var out []string
	for _, part := range strings.Split(trimmed, ",") {
		t := strings.ToUpper(strings.TrimSpace(part))
		if t == "" {
			continue
		}
		if _, ok := valid[t]; !ok {
			return nil, cli.NewExitErrorf(cli.ExitUsage, "unsupported DNS record type %q (supported: A,AAAA,CNAME,MX,TXT,NS)", part)
		}
		if _, dup := seen[t]; !dup {
			seen[t] = struct{}{}
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return nil, cli.NewExitErrorf(cli.ExitUsage, "empty --type filter")
	}
	return out, nil
}

func normalizeDNSServer(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", cli.NewExitErrorf(cli.ExitUsage, "empty --server address")
	}
	if addr, err := netip.ParseAddr(s); err == nil {
		return net.JoinHostPort(addr.String(), "53"), nil
	}
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		inner := s[1 : len(s)-1]
		if inner == "" {
			return "", cli.NewExitErrorf(cli.ExitUsage, "invalid --server address %q", raw)
		}
		return net.JoinHostPort(inner, "53"), nil
	}
	if strings.Contains(s, ":") {
		host, portStr, err := net.SplitHostPort(s)
		if err != nil || host == "" {
			return "", cli.NewExitErrorf(cli.ExitUsage, "invalid --server address %q", raw)
		}
		p, err := strconv.Atoi(portStr)
		if err != nil || p < 1 || p > 65535 {
			return "", cli.NewExitErrorf(cli.ExitUsage, "invalid --server port %q", portStr)
		}
		return net.JoinHostPort(host, strconv.Itoa(p)), nil
	}
	return net.JoinHostPort(s, "53"), nil
}

func queryDNSSystem(parentCtx context.Context, domain, qtype string, timeout time.Duration) ([]DNSRecordEntry, error) {
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	ctx, cancel := context.WithTimeout(parentCtx, timeout)
	defer cancel()

	r := net.DefaultResolver
	start := time.Now()
	var out []DNSRecordEntry

	switch qtype {
	case "A":
		ips, err := r.LookupNetIP(ctx, "ip4", domain)
		dur := roundDurMs(time.Since(start))
		if err != nil {
			return nil, err
		}
		for _, ip := range ips {
			out = append(out, DNSRecordEntry{Type: "A", Value: ip.Unmap().String(), DurationMs: dur})
		}
	case "AAAA":
		ips, err := r.LookupNetIP(ctx, "ip6", domain)
		dur := roundDurMs(time.Since(start))
		if err != nil {
			return nil, err
		}
		for _, ip := range ips {
			if ip.Is4In6() {
				continue
			}
			out = append(out, DNSRecordEntry{Type: "AAAA", Value: ip.String(), DurationMs: dur})
		}
	case "CNAME":
		cname, err := r.LookupCNAME(ctx, domain)
		dur := roundDurMs(time.Since(start))
		if err != nil {
			return nil, err
		}
		clean := strings.TrimSuffix(cname, ".")
		if clean != "" && !strings.EqualFold(clean, domain) {
			out = append(out, DNSRecordEntry{Type: "CNAME", Value: clean, DurationMs: dur})
		}
	case "MX":
		mxs, err := r.LookupMX(ctx, domain)
		dur := roundDurMs(time.Since(start))
		if err != nil {
			return nil, err
		}
		sort.Slice(mxs, func(i, j int) bool { return mxs[i].Pref < mxs[j].Pref })
		for _, mx := range mxs {
			out = append(out, DNSRecordEntry{
				Type:       "MX",
				Value:      fmt.Sprintf("%d %s", mx.Pref, strings.TrimSuffix(mx.Host, ".")),
				DurationMs: dur,
			})
		}
	case "TXT":
		txts, err := r.LookupTXT(ctx, domain)
		dur := roundDurMs(time.Since(start))
		if err != nil {
			return nil, err
		}
		for _, txt := range txts {
			out = append(out, DNSRecordEntry{Type: "TXT", Value: txt, DurationMs: dur})
		}
	case "NS":
		nss, err := r.LookupNS(ctx, domain)
		dur := roundDurMs(time.Since(start))
		if err != nil {
			return nil, err
		}
		for _, ns := range nss {
			out = append(out, DNSRecordEntry{Type: "NS", Value: strings.TrimSuffix(ns.Host, "."), DurationMs: dur})
		}
	}
	return out, nil
}

const (
	dnsTypeA     uint16 = 1
	dnsTypeNS    uint16 = 2
	dnsTypeCNAME uint16 = 5
	dnsTypeMX    uint16 = 15
	dnsTypeTXT   uint16 = 16
	dnsTypeAAAA  uint16 = 28
)

func dnsTypeCode(qtype string) (uint16, bool) {
	switch qtype {
	case "A":
		return dnsTypeA, true
	case "NS":
		return dnsTypeNS, true
	case "CNAME":
		return dnsTypeCNAME, true
	case "MX":
		return dnsTypeMX, true
	case "TXT":
		return dnsTypeTXT, true
	case "AAAA":
		return dnsTypeAAAA, true
	default:
		return 0, false
	}
}

// queryDNSWire performs a pure-Go RFC 1035 DNS lookup against serverAddr over UDP with TCP fallback on truncation.
func queryDNSWire(parentCtx context.Context, serverAddr, domain, qtype string, timeout time.Duration) ([]DNSRecordEntry, error) {
	code, ok := dnsTypeCode(qtype)
	if !ok {
		return nil, fmt.Errorf("unsupported DNS type %s", qtype)
	}
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	ctx, cancel := context.WithTimeout(parentCtx, timeout)
	defer cancel()

	var idBytes [2]byte
	_, _ = rand.Read(idBytes[:])
	txID := binary.BigEndian.Uint16(idBytes[:])

	pkt, err := buildDNSQueryPacket(txID, domain, code)
	if err != nil {
		return nil, err
	}

	start := time.Now()
	respPkt, truncated, err := exchangeDNSUDP(ctx, serverAddr, pkt, txID, timeout)
	if err != nil || truncated {
		tcpResp, tcpErr := exchangeDNSTCP(ctx, serverAddr, pkt, txID, timeout)
		if tcpErr != nil {
			if err != nil {
				return nil, err
			}
			return nil, tcpErr
		}
		respPkt = tcpResp
	}
	dur := roundDurMs(time.Since(start))

	return parseDNSResponsePacket(respPkt, txID, code, qtype, dur)
}

func buildDNSQueryPacket(txID uint16, domain string, qtype uint16) ([]byte, error) {
	buf := make([]byte, 12, 128)
	binary.BigEndian.PutUint16(buf[0:2], txID)
	binary.BigEndian.PutUint16(buf[2:4], 0x0100) // RD=1
	binary.BigEndian.PutUint16(buf[4:6], 1)      // QDCOUNT=1

	labels := strings.Split(strings.TrimSuffix(domain, "."), ".")
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 {
			return nil, fmt.Errorf("invalid domain label %q", label)
		}
		buf = append(buf, byte(len(label)))
		buf = append(buf, label...)
	}
	buf = append(buf, 0) // Root terminator

	var tail [4]byte
	binary.BigEndian.PutUint16(tail[0:2], qtype)
	binary.BigEndian.PutUint16(tail[2:4], 1) // QCLASS = IN
	buf = append(buf, tail[:]...)
	return buf, nil
}

func exchangeDNSUDP(ctx context.Context, serverAddr string, query []byte, txID uint16, timeout time.Duration) ([]byte, bool, error) {
	dialer := net.Dialer{Timeout: timeout}
	conn, err := dialer.DialContext(ctx, "udp", serverAddr)
	if err != nil {
		return nil, false, err
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(timeout))
	if _, err := conn.Write(query); err != nil {
		return nil, false, err
	}

	resp := make([]byte, 4096)
	n, err := conn.Read(resp)
	if err != nil {
		return nil, false, err
	}
	if n < 12 {
		return nil, false, errors.New("short DNS UDP response")
	}
	if binary.BigEndian.Uint16(resp[0:2]) != txID {
		return nil, false, errors.New("DNS transaction ID mismatch")
	}
	flags := binary.BigEndian.Uint16(resp[2:4])
	truncated := (flags & 0x0200) != 0
	return resp[:n], truncated, nil
}

func exchangeDNSTCP(ctx context.Context, serverAddr string, query []byte, txID uint16, timeout time.Duration) ([]byte, error) {
	dialer := net.Dialer{Timeout: timeout}
	conn, err := dialer.DialContext(ctx, "tcp", serverAddr)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(timeout))
	framed := make([]byte, 2+len(query))
	binary.BigEndian.PutUint16(framed[0:2], uint16(len(query)))
	copy(framed[2:], query)
	if _, err := conn.Write(framed); err != nil {
		return nil, err
	}

	var lenBuf [2]byte
	if _, err := io.ReadFull(conn, lenBuf[:]); err != nil {
		return nil, err
	}
	msgLen := int(binary.BigEndian.Uint16(lenBuf[:]))
	if msgLen < 12 {
		return nil, errors.New("short DNS TCP response")
	}
	resp := make([]byte, msgLen)
	if _, err := io.ReadFull(conn, resp); err != nil {
		return nil, err
	}
	if binary.BigEndian.Uint16(resp[0:2]) != txID {
		return nil, errors.New("DNS transaction ID mismatch")
	}
	return resp, nil
}

func parseDNSResponsePacket(msg []byte, txID uint16, wantCode uint16, wantType string, durMs float64) ([]DNSRecordEntry, error) {
	if len(msg) < 12 {
		return nil, errors.New("DNS message truncated")
	}
	if binary.BigEndian.Uint16(msg[0:2]) != txID {
		return nil, errors.New("DNS transaction ID mismatch")
	}
	flags := binary.BigEndian.Uint16(msg[2:4])
	rcode := flags & 0x000F
	if rcode != 0 {
		return nil, fmt.Errorf("DNS error RCODE=%d", rcode)
	}

	qdCount := int(binary.BigEndian.Uint16(msg[4:6]))
	anCount := int(binary.BigEndian.Uint16(msg[6:8]))

	off := 12
	for i := 0; i < qdCount; i++ {
		_, nextOff, err := readDNSName(msg, off)
		if err != nil {
			return nil, err
		}
		if nextOff+4 > len(msg) {
			return nil, errors.New("truncated DNS question section")
		}
		off = nextOff + 4
	}

	var out []DNSRecordEntry
	for i := 0; i < anCount; i++ {
		_, nextOff, err := readDNSName(msg, off)
		if err != nil {
			return nil, err
		}
		if nextOff+10 > len(msg) {
			return nil, errors.New("truncated DNS answer header")
		}
		rtype := binary.BigEndian.Uint16(msg[nextOff : nextOff+2])
		ttl := binary.BigEndian.Uint32(msg[nextOff+4 : nextOff+8])
		rdLen := int(binary.BigEndian.Uint16(msg[nextOff+8 : nextOff+10]))
		rdataOff := nextOff + 10
		if rdataOff+rdLen > len(msg) {
			return nil, errors.New("truncated DNS RDATA")
		}
		off = rdataOff + rdLen

		if rtype != wantCode {
			continue
		}

		val, err := decodeDNSRData(msg, rdataOff, rdLen, rtype)
		if err != nil {
			continue
		}
		out = append(out, DNSRecordEntry{
			Type:       wantType,
			Value:      val,
			TTL:        ttl,
			DurationMs: durMs,
		})
	}
	return out, nil
}

func decodeDNSRData(msg []byte, off, rdLen int, rtype uint16) (string, error) {
	rdata := msg[off : off+rdLen]
	switch rtype {
	case dnsTypeA:
		if len(rdata) != 4 {
			return "", errors.New("invalid A record length")
		}
		return netip.AddrFrom4([4]byte{rdata[0], rdata[1], rdata[2], rdata[3]}).String(), nil
	case dnsTypeAAAA:
		if len(rdata) != 16 {
			return "", errors.New("invalid AAAA record length")
		}
		var b [16]byte
		copy(b[:], rdata)
		return netip.AddrFrom16(b).String(), nil
	case dnsTypeCNAME, dnsTypeNS:
		name, _, err := readDNSName(msg, off)
		return name, err
	case dnsTypeMX:
		if len(rdata) < 3 {
			return "", errors.New("invalid MX record length")
		}
		pref := binary.BigEndian.Uint16(rdata[0:2])
		host, _, err := readDNSName(msg, off+2)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%d %s", pref, host), nil
	case dnsTypeTXT:
		var sb strings.Builder
		pos := 0
		for pos < len(rdata) {
			sLen := int(rdata[pos])
			pos++
			if pos+sLen > len(rdata) {
				return "", errors.New("invalid TXT string length")
			}
			sb.Write(rdata[pos : pos+sLen])
			pos += sLen
		}
		return sb.String(), nil
	default:
		return "", errors.New("unsupported RDATA type")
	}
}

func readDNSName(msg []byte, start int) (string, int, error) {
	var labels []string
	off := start
	nextOff := -1
	jumps := 0

	for {
		if off >= len(msg) {
			return "", 0, errors.New("DNS name offset out of bounds")
		}
		b := msg[off]
		if b == 0 {
			if nextOff < 0 {
				nextOff = off + 1
			}
			break
		}
		// Compression pointer: top two bits 11
		if b&0xC0 == 0xC0 {
			if off+1 >= len(msg) {
				return "", 0, errors.New("truncated DNS compression pointer")
			}
			if nextOff < 0 {
				nextOff = off + 2
			}
			ptr := int(uint16(b&0x3F)<<8 | uint16(msg[off+1]))
			off = ptr
			jumps++
			if jumps > 64 {
				return "", 0, errors.New("DNS compression pointer loop detected")
			}
			continue
		}
		if b&0xC0 != 0 {
			return "", 0, errors.New("invalid DNS label length prefix")
		}
		lLen := int(b)
		off++
		if off+lLen > len(msg) {
			return "", 0, errors.New("DNS label exceeds packet bounds")
		}
		labels = append(labels, string(msg[off:off+lLen]))
		off += lLen
	}
	return strings.Join(labels, "."), nextOff, nil
}

func validateHostPortTarget(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	host, portStr, err := net.SplitHostPort(s)
	if err != nil || host == "" {
		return "", cli.NewExitErrorf(cli.ExitUsage, "invalid target %q (expected host:port)", raw)
	}
	p, err := strconv.Atoi(portStr)
	if err != nil || p < 1 || p > 65535 {
		return "", cli.NewExitErrorf(cli.ExitUsage, "invalid port %q in target %q (must be 1..65535)", portStr, raw)
	}
	return net.JoinHostPort(host, strconv.Itoa(p)), nil
}

func roundMs(v float64) float64 {
	return math.Round(v*100) / 100
}

func roundDurMs(d time.Duration) float64 {
	return roundMs(float64(d.Microseconds()) / 1000.0)
}
