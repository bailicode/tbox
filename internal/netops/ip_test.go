package netops

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/bailicode/saber/internal/cli"
)

func TestInterfaceClassifierAndSorting(t *testing.T) {
	cases := []struct {
		name     string
		flags    net.Flags
		mac      string
		ip       string
		wantKind string
	}{
		{"Ethernet", net.FlagUp, "bc:24:11:aa:bb:cc", "192.168.1.25", KindPhysical},
		{"Wi-Fi", net.FlagUp, "a4:83:e7:11:22:33", "10.0.0.18", KindPhysical},
		{"vEthernet (WSL (Hyper-V firewall))", net.FlagUp, "00:15:5d:aa:bb:cc", "172.24.16.1", KindVirtual},
		{"vEthernet (Default Switch)", net.FlagUp, "00:15:5d:01:02:03", "172.19.0.1", KindVirtual},
		{"docker0", net.FlagUp, "02:42:ac:11:00:01", "172.17.0.1", KindVirtual},
		{"VMware Network Adapter VMnet8", net.FlagUp, "00:50:56:c0:00:08", "192.168.137.1", KindVirtual},
		{"CustomAdapterWithVMwareOUI", net.FlagUp, "00:0c:29:12:34:56", "192.168.80.10", KindVirtual},
		{"Tailscale", net.FlagUp, "", "100.90.12.34", KindProxyTun},
		{"eth-cgnat", net.FlagUp, "aa:bb:cc:dd:ee:ff", "100.64.5.9", KindProxyTun},
		{"Mihomo", net.FlagUp, "", "198.18.0.1", KindProxyTun},
		{"Clash", net.FlagUp, "", "198.19.1.1", KindProxyTun},
		{"wg0", net.FlagUp | net.FlagPointToPoint, "", "10.66.66.2", KindProxyTun},
		{"lo", net.FlagUp | net.FlagLoopback, "", "127.0.0.1", KindLoopback},
	}

	for _, tc := range cases {
		var hw net.HardwareAddr
		if tc.mac != "" {
			hw, _ = net.ParseMAC(tc.mac)
		}
		addr := netip.MustParseAddr(tc.ip)
		gotKind, _ := classifyInterfaceAddress(tc.name, tc.flags, hw, addr)
		if gotKind != tc.wantKind {
			t.Fatalf("classifyInterfaceAddress(%q, %q) = %q, want %q", tc.name, tc.ip, gotKind, tc.wantKind)
		}
	}

	// Verify primary physical LAN IPv4 beats Clash Fake-IP default route (198.18.0.1) and WSL/Docker/Tailscale
	mockEntries := []IPAddressEntry{
		{Interface: "vEthernet (WSL)", Kind: KindVirtual, Family: "ipv4", IP: "172.25.0.1", Up: true},
		{Interface: "Mihomo", Kind: KindProxyTun, Family: "ipv4", IP: "198.18.0.1", Up: true},
		{Interface: "Tailscale", Kind: KindProxyTun, Family: "ipv4", IP: "100.88.1.5", Up: true},
		{Interface: "Ethernet", Kind: KindPhysical, Family: "ipv4", IP: "192.168.31.100", Up: true},
	}
	hijackedRoute := netip.MustParseAddr("198.18.0.1")
	primary := selectPrimaryIP(mockEntries, "ipv4", hijackedRoute)
	if primary != "192.168.31.100" {
		t.Fatalf("selectPrimaryIP with Clash TUN route = %q, want 192.168.31.100", primary)
	}
	for i := range mockEntries {
		if mockEntries[i].IP == primary {
			mockEntries[i].Primary = true
		}
	}
	sortIPEntries(mockEntries)
	if mockEntries[0].IP != "192.168.31.100" || mockEntries[0].Kind != KindPhysical {
		t.Fatalf("expected physical LAN IP sorted first, got %+v", mockEntries[0])
	}
}

func TestIPCommandsLive(t *testing.T) {
	stdout, _, code, err := execRootArgs(t, nil, "ip", "--all", "--json")
	if err != nil || code != cli.ExitOK {
		t.Fatalf("saber ip --all --json failed (code=%d): %v", code, err)
	}
	var payload struct {
		PrimaryIP  string           `json:"primary_ip"`
		Interfaces []IPAddressEntry `json:"interfaces"`
	}
	if uErr := json.Unmarshal([]byte(stdout), &payload); uErr != nil {
		t.Fatalf("invalid ip JSON %q: %v", stdout, uErr)
	}
	if len(payload.Interfaces) == 0 {
		t.Fatal("expected at least loopback interface from saber ip --all")
	}

	shortOut, _, code, err := execRootArgs(t, nil, "ip", "--short")
	if err != nil || code != cli.ExitOK {
		t.Fatalf("saber ip --short failed (code=%d): %v", code, err)
	}
	if _, pErr := netip.ParseAddr(strings.TrimSpace(shortOut)); pErr != nil {
		t.Fatalf("saber ip --short produced non-IP %q: %v", shortOut, pErr)
	}
}

func TestIPPubMultiEndpointFallback(t *testing.T) {
	srvFail := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "bad gateway", http.StatusBadGateway)
	}))
	defer srvFail.Close()

	srvGarbage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<html>captive portal</html>"))
	}))
	defer srvGarbage.Close()

	srvOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("203.0.113.42\n"))
	}))
	defer srvOK.Close()

	endpoints := strings.Join([]string{srvFail.URL, srvGarbage.URL, srvOK.URL}, ",")
	stdout, _, code, err := execRootArgs(t, nil, "ip", "pub", "--endpoint", endpoints, "-t", "2s")
	if err != nil || code != cli.ExitOK {
		t.Fatalf("saber ip pub fallback failed (code=%d): %v", code, err)
	}
	if strings.TrimSpace(stdout) != "203.0.113.42" {
		t.Fatalf("saber ip pub = %q, want 203.0.113.42", stdout)
	}

	jsonOut, _, code, err := execRootArgs(t, nil, "ip", "pub", "--endpoint", endpoints, "--json")
	if err != nil || code != cli.ExitOK {
		t.Fatalf("saber ip pub --json failed: %v", err)
	}
	var pubRes PublicIPResult
	if uErr := json.Unmarshal([]byte(jsonOut), &pubRes); uErr != nil || pubRes.IP != "203.0.113.42" || pubRes.Endpoint != srvOK.URL {
		t.Fatalf("unexpected pub JSON %q: %+v (%v)", jsonOut, pubRes, uErr)
	}

	// All endpoints fail -> ExitError
	badEndpoints := strings.Join([]string{srvFail.URL, srvGarbage.URL}, ",")
	_, _, code, _ = execRootArgs(t, nil, "ip", "pub", "--endpoint", badEndpoints, "-t", "1s")
	if code != cli.ExitError {
		t.Fatalf("saber ip pub all-fail code = %d, want %d", code, cli.ExitError)
	}
}

func TestIPCIDRCalculator(t *testing.T) {
	// /22 IPv4 subnet
	jsonOut, _, code, err := execRootArgs(t, nil, "ip", "cidr", "10.0.2.15/22", "--json")
	if err != nil || code != cli.ExitOK {
		t.Fatalf("saber ip cidr 10.0.2.15/22 failed (code=%d): %v", code, err)
	}
	var v4 CIDRInfo
	if uErr := json.Unmarshal([]byte(jsonOut), &v4); uErr != nil {
		t.Fatalf("unmarshal CIDR JSON: %v", uErr)
	}
	if v4.CIDR != "10.0.0.0/22" || v4.Network != "10.0.0.0" || v4.Broadcast != "10.0.3.255" ||
		v4.Netmask != "255.255.252.0" || v4.Wildcard != "0.0.3.255" ||
		v4.FirstUsable != "10.0.0.1" || v4.LastUsable != "10.0.3.254" ||
		v4.UsableHosts.String() != "1022" || !strings.Contains(v4.Scope, "RFC 1918") {
		t.Fatalf("unexpected /22 CIDR result: %+v", v4)
	}

	// /31 RFC 3021 and /32 single host
	p31, err := calculateCIDR("192.168.1.10/31")
	if err != nil || p31.UsableHosts.String() != "2" || p31.FirstUsable != "192.168.1.10" || p31.LastUsable != "192.168.1.11" {
		t.Fatalf("unexpected /31 CIDR: %+v (%v)", p31, err)
	}
	p32, err := calculateCIDR("192.168.1.10/32")
	if err != nil || p32.UsableHosts.String() != "1" {
		t.Fatalf("unexpected /32 CIDR: %+v (%v)", p32, err)
	}

	// IPv6 /64 (2^64 = 18446744073709551616, exceeds uint64 max!)
	v6Out, _, code, err := execRootArgs(t, nil, "ip", "cidr", "2001:db8::abcd/64", "--json")
	if err != nil || code != cli.ExitOK {
		t.Fatalf("saber ip cidr v6 failed: %v", err)
	}
	var v6 CIDRInfo
	dec := json.NewDecoder(strings.NewReader(v6Out))
	dec.UseNumber()
	if uErr := dec.Decode(&v6); uErr != nil {
		t.Fatalf("decode v6 CIDR JSON: %v", uErr)
	}
	if v6.Network != "2001:db8::" || v6.LastUsable != "2001:db8::ffff:ffff:ffff:ffff" || v6.UsableHosts.String() != "18446744073709551616" {
		t.Fatalf("unexpected v6 /64 CIDR: %+v", v6)
	}

	// Invalid CIDR -> ExitUsage
	_, _, code, _ = execRootArgs(t, nil, "ip", "cidr", "999.999.1.1/24")
	if code != cli.ExitUsage {
		t.Fatalf("invalid CIDR exit code = %d, want %d", code, cli.ExitUsage)
	}
}
