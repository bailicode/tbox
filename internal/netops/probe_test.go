package netops

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/json"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bailicode/saber/internal/cli"
)

func TestProbeTCPAndTcpingAlias(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	target := ln.Addr().String()
	go func() {
		for {
			c, aErr := ln.Accept()
			if aErr != nil {
				return
			}
			_ = c.Close()
		}
	}()

	stdout, _, code, err := execRootArgs(t, nil, "probe", "tcping", target, "-c", "3", "-i", "10ms", "-t", "1s", "--json")
	if err != nil || code != cli.ExitOK {
		t.Fatalf("probe tcping failed (code=%d): %v", code, err)
	}
	var report TCPProbeReport
	if uErr := json.Unmarshal([]byte(stdout), &report); uErr != nil {
		t.Fatalf("unmarshal TCPProbeReport: %v", uErr)
	}
	if report.Sent != 3 || report.Succeeded != 3 || report.Failed != 0 || report.LossPercent != 0 {
		t.Fatalf("unexpected TCPProbeReport: %+v", report)
	}

	// Close listener so 100% loss triggers ExitError while still outputting JSON
	_ = ln.Close()
	failJSON, _, code, _ := execRootArgs(t, nil, "probe", "tcp", target, "-c", "2", "-i", "5ms", "-t", "150ms", "--json")
	if code != cli.ExitError {
		t.Fatalf("expected ExitError on 100%% loss, got %d", code)
	}
	var failReport TCPProbeReport
	if uErr := json.Unmarshal([]byte(failJSON), &failReport); uErr != nil || failReport.LossPercent != 100 {
		t.Fatalf("unexpected fail TCPProbeReport %q: %+v (%v)", failJSON, failReport, uErr)
	}

	// Bad target -> ExitUsage
	_, _, code, _ = execRootArgs(t, nil, "probe", "tcp", "missing-port")
	if code != cli.ExitUsage {
		t.Fatalf("probe tcp bad target code = %d, want %d", code, cli.ExitUsage)
	}
}

func TestProbeHTTP(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/done", http.StatusFound)
	})
	mux.HandleFunc("/done", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Saber-Probe") != "yes" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("ok"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	stdout, _, code, err := execRootArgs(
		t, nil,
		"probe", "http", srv.URL+"/start",
		"-H", "X-Saber-Probe: yes",
		"--expect-status", "201",
		"--json",
	)
	if err != nil || code != cli.ExitOK {
		t.Fatalf("probe http failed (code=%d): %v", code, err)
	}
	var rep HTTPProbeReport
	if uErr := json.Unmarshal([]byte(stdout), &rep); uErr != nil {
		t.Fatalf("unmarshal HTTPProbeReport: %v", uErr)
	}
	if rep.StatusCode != 201 || rep.Redirects != 1 || !strings.HasSuffix(rep.FinalURL, "/done") {
		t.Fatalf("unexpected HTTPProbeReport: %+v", rep)
	}

	// Mismatched --expect-status -> ExitError
	_, _, code, _ = execRootArgs(t, nil, "probe", "http", srv.URL+"/done", "-H", "X-Saber-Probe: yes", "--expect-status", "200")
	if code != cli.ExitError {
		t.Fatalf("expected ExitError on status mismatch, got %d", code)
	}

	// Invalid URL / header -> ExitUsage
	_, _, code, _ = execRootArgs(t, nil, "probe", "http", "ftp://example.com")
	if code != cli.ExitUsage {
		t.Fatalf("expected ExitUsage on ftp:// URL, got %d", code)
	}
	_, _, code, _ = execRootArgs(t, nil, "probe", "http", srv.URL, "-H", "MalformedHeader")
	if code != cli.ExitUsage {
		t.Fatalf("expected ExitUsage on malformed header, got %d", code)
	}
}

func startCustomTLSServer(t *testing.T, notBefore, notAfter time.Time) (string, func()) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(42),
		Subject:      pkix.Name{CommonName: "saber-test.local"},
		Issuer:       pkix.Name{CommonName: "saber-ca.local"},
		NotBefore:    notBefore,
		NotAfter:     notAfter,
		DNSNames:     []string{"saber-test.local", "localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("CreateCertificate: %v", err)
	}
	cert := tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  priv,
	}

	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{cert},
	})
	if err != nil {
		t.Fatalf("tls.Listen: %v", err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			c, aErr := ln.Accept()
			if aErr != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				if tc, ok := conn.(*tls.Conn); ok {
					_ = tc.Handshake()
				}
			}(c)
		}
	}()

	return ln.Addr().String(), func() {
		_ = ln.Close()
		<-done
	}
}

func TestProbeTLS(t *testing.T) {
	now := time.Now()
	validAddr, stopValid := startCustomTLSServer(t, now.Add(-1*time.Hour), now.Add(60*24*time.Hour))
	defer stopValid()

	// 1. Self-signed without -k fails trust verification (ExitError) while still reporting cert metadata in JSON
	untrustedOut, _, code, _ := execRootArgs(t, nil, "probe", "tls", validAddr, "--servername", "saber-test.local", "--json")
	if code != cli.ExitError {
		t.Fatalf("expected ExitError on self-signed cert without -k, got %d", code)
	}
	var rep TLSProbeReport
	if uErr := json.Unmarshal([]byte(untrustedOut), &rep); uErr != nil {
		t.Fatalf("unmarshal TLSProbeReport: %v", uErr)
	}
	if !strings.Contains(rep.Subject, "saber-test.local") || rep.Verified {
		t.Fatalf("unexpected untrusted TLSProbeReport: %+v", rep)
	}

	// 2. With -k and --warn-days 30 -> passes (60 days remaining >= 30)
	okOut, _, code, err := execRootArgs(t, nil, "probe", "tls", validAddr, "-k", "--servername", "saber-test.local", "--warn-days", "30", "--json")
	if err != nil || code != cli.ExitOK {
		t.Fatalf("probe tls -k failed (code=%d): %v", code, err)
	}
	if uErr := json.Unmarshal([]byte(okOut), &rep); uErr != nil || rep.DaysRemaining < 58 || rep.Expired {
		t.Fatalf("unexpected valid TLSProbeReport: %+v (%v)", rep, uErr)
	}

	// 3. With -k and --warn-days 90 -> fails warn threshold (ExitError)
	_, _, code, _ = execRootArgs(t, nil, "probe", "tls", validAddr, "-k", "--warn-days", "90")
	if code != cli.ExitError {
		t.Fatalf("expected ExitError when daysRemaining < warn-days, got %d", code)
	}

	// 4. Already expired certificate -> fails even with -k!
	expiredAddr, stopExpired := startCustomTLSServer(t, now.Add(-72*time.Hour), now.Add(-24*time.Hour))
	defer stopExpired()

	expOut, _, code, _ := execRootArgs(t, nil, "probe", "tls", expiredAddr, "-k", "--warn-days", "0", "--json")
	if code != cli.ExitError {
		t.Fatalf("expected ExitError on expired cert, got %d", code)
	}
	if uErr := json.Unmarshal([]byte(expOut), &rep); uErr != nil || !rep.Expired || rep.DaysRemaining >= 0 {
		t.Fatalf("expected expired report, got %+v (%v)", rep, uErr)
	}
}

func startMockDNSServer(t *testing.T) (string, func()) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("ListenPacket: %v", err)
	}

	encodeLabels := func(name string) []byte {
		var out []byte
		for _, lbl := range strings.Split(strings.TrimSuffix(name, "."), ".") {
			out = append(out, byte(len(lbl)))
			out = append(out, lbl...)
		}
		out = append(out, 0)
		return out
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 1024)
		for {
			n, clientAddr, rErr := pc.ReadFrom(buf)
			if rErr != nil {
				return
			}
			if n < 12 {
				continue
			}
			req := make([]byte, n)
			copy(req, buf[:n])

			txID := binary.BigEndian.Uint16(req[0:2])
			qName, nextOff, nErr := readDNSName(req, 12)
			if nErr != nil || nextOff+4 > len(req) {
				continue
			}
			qType := binary.BigEndian.Uint16(req[nextOff : nextOff+2])

			resp := make([]byte, 12)
			binary.BigEndian.PutUint16(resp[0:2], txID)
			binary.BigEndian.PutUint16(resp[4:6], 1) // QDCOUNT=1

			if strings.EqualFold(qName, "missing.example.test") {
				binary.BigEndian.PutUint16(resp[2:4], 0x8183) // NXDOMAIN (RCODE=3)
				resp = append(resp, req[12:nextOff+4]...)
				_, _ = pc.WriteTo(resp, clientAddr)
				continue
			}

			var rdata []byte
			switch qType {
			case dnsTypeA:
				rdata = []byte{93, 184, 216, 34}
			case dnsTypeAAAA:
				ip6 := net.ParseIP("2606:2800:220:1:248:1893:25c8:1946").To16()
				rdata = ip6
			case dnsTypeCNAME:
				rdata = encodeLabels("edge.example.test")
			case dnsTypeNS:
				rdata = encodeLabels("ns1.example.test")
			case dnsTypeMX:
				rdata = []byte{0, 10}
				rdata = append(rdata, encodeLabels("mail.example.test")...)
			case dnsTypeTXT:
				txt := "v=spf1 include:example.test -all"
				rdata = append([]byte{byte(len(txt))}, []byte(txt)...)
			}

			binary.BigEndian.PutUint16(resp[2:4], 0x8180) // Standard response, NOERROR
			if len(rdata) > 0 {
				binary.BigEndian.PutUint16(resp[6:8], 1) // ANCOUNT=1
			}
			resp = append(resp, req[12:nextOff+4]...) // Echo Question
			if len(rdata) > 0 {
				// Pointer to QNAME at offset 12 (0xC00C)
				var rrHdr [12]byte
				binary.BigEndian.PutUint16(rrHdr[0:2], 0xC00C)
				binary.BigEndian.PutUint16(rrHdr[2:4], qType)
				binary.BigEndian.PutUint16(rrHdr[4:6], 1) // IN
				binary.BigEndian.PutUint32(rrHdr[6:10], 300)
				binary.BigEndian.PutUint16(rrHdr[10:12], uint16(len(rdata)))
				resp = append(resp, rrHdr[:]...)
				resp = append(resp, rdata...)
			}
			_, _ = pc.WriteTo(resp, clientAddr)
		}
	}()

	return pc.LocalAddr().String(), func() {
		_ = pc.Close()
		<-done
	}
}

func TestProbeDNS(t *testing.T) {
	dnsAddr, stopDNS := startMockDNSServer(t)
	defer stopDNS()

	stdout, _, code, err := execRootArgs(t, nil, "probe", "dns", "example.test", "--server", dnsAddr, "--json")
	if err != nil || code != cli.ExitOK {
		t.Fatalf("probe dns failed (code=%d): %v", code, err)
	}
	var rep DNSProbeReport
	if uErr := json.Unmarshal([]byte(stdout), &rep); uErr != nil {
		t.Fatalf("unmarshal DNSProbeReport: %v", uErr)
	}
	if len(rep.Records) != 6 {
		t.Fatalf("expected 6 DNS records (A,AAAA,CNAME,MX,TXT,NS), got %d: %+v", len(rep.Records), rep.Records)
	}

	// Filter --type A,MX
	textOut, _, code, err := execRootArgs(t, nil, "probe", "dns", "example.test", "--server", dnsAddr, "--type", "A,MX")
	if err != nil || code != cli.ExitOK {
		t.Fatalf("probe dns --type A,MX failed: %v", err)
	}
	if !strings.Contains(textOut, "93.184.216.34") || !strings.Contains(textOut, "10 mail.example.test") {
		t.Fatalf("unexpected probe dns text output:\n%s", textOut)
	}

	// NXDOMAIN -> ExitError
	_, _, code, _ = execRootArgs(t, nil, "probe", "dns", "missing.example.test", "--server", dnsAddr)
	if code != cli.ExitError {
		t.Fatalf("expected ExitError on NXDOMAIN, got %d", code)
	}

	// Invalid --type -> ExitUsage
	_, _, code, _ = execRootArgs(t, nil, "probe", "dns", "example.test", "--type", "INVALID")
	if code != cli.ExitUsage {
		t.Fatalf("expected ExitUsage on invalid --type, got %d", code)
	}
}
