package netops

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bailicode/saber/internal/cli"
)

func TestFSStaticPortFallbackAndStrictPort(t *testing.T) {
	rootDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootDir, "hello.txt"), []byte("saber-fs-ok"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	// Occupy a TCP port to test both --strict-port conflict and auto-increment fallback
	blocker, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen: %v", err)
	}
	defer blocker.Close()
	busyPort := blocker.Addr().(*net.TCPAddr).Port

	// 1. StrictPort must fail with ExitConflict
	_, _, _, strictErr := NewFSServer(FSOptions{
		RootDir:    rootDir,
		Host:       "127.0.0.1",
		Port:       busyPort,
		StrictPort: true,
	})
	if cli.ExitCode(strictErr) != cli.ExitConflict {
		t.Fatalf("expected ExitConflict on busy --strict-port, got code=%d (%v)", cli.ExitCode(strictErr), strictErr)
	}

	// 2. Non-strict auto-increments to a free port >= busyPort+1
	srv, ln, meta, err := NewFSServer(FSOptions{
		RootDir:    rootDir,
		Host:       "127.0.0.1",
		Port:       busyPort,
		StrictPort: false,
	})
	if err != nil {
		t.Fatalf("NewFSServer auto-increment failed: %v", err)
	}
	boundPort := ln.Addr().(*net.TCPAddr).Port
	if boundPort <= busyPort {
		_ = ln.Close()
		t.Fatalf("expected auto-incremented port > %d, got %d", busyPort, boundPort)
	}

	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	})

	resp, err := http.Get(meta.URL + "hello.txt")
	if err != nil {
		t.Fatalf("GET hello.txt: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "saber-fs-ok" {
		t.Fatalf("GET hello.txt = (%d, %q), want (200, saber-fs-ok)", resp.StatusCode, string(body))
	}
}

func TestFSBasicAuth(t *testing.T) {
	rootDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootDir, "secret.txt"), []byte("top-secret"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	// Invalid --auth without colon -> ExitUsage
	_, _, _, badErr := NewFSServer(FSOptions{
		RootDir: rootDir,
		Port:    0,
		Auth:    "nocolon",
	})
	if cli.ExitCode(badErr) != cli.ExitUsage {
		t.Fatalf("expected ExitUsage on invalid --auth, got %d", cli.ExitCode(badErr))
	}

	srv, ln, meta, err := NewFSServer(FSOptions{
		RootDir: rootDir,
		Host:    "127.0.0.1",
		Port:    0,
		Auth:    "admin:s3cr3t!",
	})
	if err != nil {
		t.Fatalf("NewFSServer: %v", err)
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	// 1. No auth -> 401
	resp, err := http.Get(meta.URL + "secret.txt")
	if err != nil {
		t.Fatalf("GET unauth: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(resp.Header.Get("WWW-Authenticate"), "Basic") {
		t.Fatalf("expected 401 Basic challenge, got %d (%q)", resp.StatusCode, resp.Header.Get("WWW-Authenticate"))
	}

	// 2. Wrong password -> 401
	reqWrong, _ := http.NewRequest(http.MethodGet, meta.URL+"secret.txt", nil)
	reqWrong.SetBasicAuth("admin", "wrong")
	respWrong, err := http.DefaultClient.Do(reqWrong)
	if err != nil {
		t.Fatalf("GET wrong auth: %v", err)
	}
	_ = respWrong.Body.Close()
	if respWrong.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong password, got %d", respWrong.StatusCode)
	}

	// 3. Correct credentials -> 200
	reqOK, _ := http.NewRequest(http.MethodGet, meta.URL+"secret.txt", nil)
	reqOK.SetBasicAuth("admin", "s3cr3t!")
	respOK, err := http.DefaultClient.Do(reqOK)
	if err != nil {
		t.Fatalf("GET valid auth: %v", err)
	}
	data, _ := io.ReadAll(respOK.Body)
	_ = respOK.Body.Close()
	if respOK.StatusCode != http.StatusOK || string(data) != "top-secret" {
		t.Fatalf("expected (200, top-secret), got (%d, %q)", respOK.StatusCode, string(data))
	}
}

func TestFSUploadCollisionAndRootJailSafety(t *testing.T) {
	parentDir := t.TempDir()
	rootDir := filepath.Join(parentDir, "jail")
	outsideDir := filepath.Join(parentDir, "outside")
	if err := os.MkdirAll(rootDir, 0o755); err != nil {
		t.Fatalf("MkdirAll jail: %v", err)
	}
	if err := os.MkdirAll(outsideDir, 0o755); err != nil {
		t.Fatalf("MkdirAll outside: %v", err)
	}
	if err := os.WriteFile(filepath.Join(outsideDir, "sensitive.txt"), []byte("do-not-read"), 0o644); err != nil {
		t.Fatalf("WriteFile outside: %v", err)
	}

	// 1. Upload disabled by default -> 405 Method Not Allowed
	srvRO, lnRO, metaRO, err := NewFSServer(FSOptions{
		RootDir: rootDir,
		Host:    "127.0.0.1",
		Port:    0,
		Upload:  false,
	})
	if err != nil {
		t.Fatalf("NewFSServer RO: %v", err)
	}
	go func() { _ = srvRO.Serve(lnRO) }()
	t.Cleanup(func() { _ = srvRO.Close() })

	putRO, _ := http.NewRequest(http.MethodPut, metaRO.URL+"upload/a.txt", strings.NewReader("hi"))
	respRO, err := http.DefaultClient.Do(putRO)
	if err != nil {
		t.Fatalf("PUT RO: %v", err)
	}
	_ = respRO.Body.Close()
	if respRO.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 when --upload=false, got %d", respRO.StatusCode)
	}

	// 2. Upload enabled
	srv, ln, meta, err := NewFSServer(FSOptions{
		RootDir: rootDir,
		Host:    "127.0.0.1",
		Port:    0,
		Upload:  true,
	})
	if err != nil {
		t.Fatalf("NewFSServer RW: %v", err)
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	uploadMultipart := func(rawFilename, content string) int {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		hdr := make(textproto.MIMEHeader)
		hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, rawFilename))
		hdr.Set("Content-Type", "application/octet-stream")
		part, cErr := mw.CreatePart(hdr)
		if cErr != nil {
			t.Fatalf("CreatePart: %v", cErr)
		}
		_, _ = part.Write([]byte(content))
		_ = mw.Close()

		req, _ := http.NewRequest(http.MethodPost, meta.URL+"upload", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		resp, dErr := http.DefaultClient.Do(req)
		if dErr != nil {
			t.Fatalf("POST /upload: %v", dErr)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		return resp.StatusCode
	}

	// First upload -> report.txt
	if code := uploadMultipart("report.txt", "version-0"); code != http.StatusCreated {
		t.Fatalf("first multipart upload status = %d, want 201", code)
	}
	// Second upload -> report_1.txt (collision auto-rename!)
	if code := uploadMultipart("report.txt", "version-1"); code != http.StatusCreated {
		t.Fatalf("second multipart upload status = %d, want 201", code)
	}
	// Third upload via PUT /upload/report.txt with Accept: application/json -> report_2.txt
	putReq, _ := http.NewRequest(http.MethodPut, meta.URL+"upload/report.txt", strings.NewReader("version-2"))
	putReq.Header.Set("Accept", "application/json")
	putResp, err := http.DefaultClient.Do(putReq)
	if err != nil {
		t.Fatalf("PUT /upload/report.txt: %v", err)
	}
	putBody, _ := io.ReadAll(putResp.Body)
	_ = putResp.Body.Close()
	if putResp.StatusCode != http.StatusCreated {
		t.Fatalf("PUT /upload/report.txt status = %d, want 201", putResp.StatusCode)
	}
	if ct := putResp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("PUT /upload with Accept: application/json Content-Type = %q, want application/json", ct)
	}
	if !strings.Contains(string(putBody), `"saved_as": "report_2.txt"`) {
		t.Fatalf("unexpected JSON upload response body: %s", string(putBody))
	}

	// Fourth upload without Accept header -> plain text Content-Type
	plainPutReq, _ := http.NewRequest(http.MethodPut, meta.URL+"upload/plain.txt", strings.NewReader("plain-body"))
	plainPutResp, err := http.DefaultClient.Do(plainPutReq)
	if err != nil {
		t.Fatalf("PUT /upload/plain.txt: %v", err)
	}
	_ = plainPutResp.Body.Close()
	if plainPutResp.StatusCode != http.StatusCreated {
		t.Fatalf("PUT /upload/plain.txt status = %d, want 201", plainPutResp.StatusCode)
	}
	if ct := plainPutResp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") {
		t.Fatalf("PUT /upload default Content-Type = %q, want text/plain; charset=utf-8", ct)
	}

	for name, want := range map[string]string{
		"report.txt":   "version-0",
		"report_1.txt": "version-1",
		"report_2.txt": "version-2",
	} {
		got, rErr := os.ReadFile(filepath.Join(rootDir, name))
		if rErr != nil || string(got) != want {
			t.Fatalf("saved file %s = (%q, %v), want %q", name, string(got), rErr, want)
		}
	}

	// 3. Traversal attacks via multipart filename
	for _, evilName := range []string{"../pwn.txt", `..\pwn.txt`, "/etc/passwd", `C:\evil.exe`, ".."} {
		if code := uploadMultipart(evilName, "evil"); code != http.StatusBadRequest {
			t.Fatalf("multipart evil filename %q returned %d, want 400", evilName, code)
		}
	}

	// 4. Raw uncleaned HTTP wire path traversal attacks (`curl --path-as-is` equivalent)
	sendRawHTTP := func(method, rawTarget, body string) int {
		conn, dErr := net.DialTimeout("tcp", ln.Addr().String(), time.Second)
		if dErr != nil {
			t.Fatalf("raw Dial: %v", dErr)
		}
		defer conn.Close()
		reqText := fmt.Sprintf(
			"%s %s HTTP/1.1\r\nHost: %s\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
			method, rawTarget, ln.Addr().String(), len(body), body,
		)
		if _, wErr := conn.Write([]byte(reqText)); wErr != nil {
			t.Fatalf("raw Write: %v", wErr)
		}
		resp, pErr := http.ReadResponse(bufio.NewReader(conn), nil)
		if pErr != nil {
			t.Fatalf("ReadResponse(%s %s): %v", method, rawTarget, pErr)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}

	for _, rawAttack := range []string{
		"/upload/../../outside/pwn.txt",
		"/upload/%2e%2e/%2e%2e/outside/pwn.txt",
		`/upload/..\..\outside\pwn.txt`,
	} {
		code := sendRawHTTP("PUT", rawAttack, "pwned")
		if code != http.StatusBadRequest && code != http.StatusForbidden {
			t.Fatalf("PUT %s returned %d, expected 400 or 403", rawAttack, code)
		}
	}

	for _, rawGetAttack := range []string{
		"/../outside/sensitive.txt",
		"/%2e%2e/outside/sensitive.txt",
	} {
		code := sendRawHTTP("GET", rawGetAttack, "")
		if code != http.StatusBadRequest && code != http.StatusForbidden {
			t.Fatalf("GET %s returned %d, expected 400 or 403", rawGetAttack, code)
		}
	}

	if _, statErr := os.Stat(filepath.Join(outsideDir, "pwn.txt")); !os.IsNotExist(statErr) {
		t.Fatal("traversal attack created file outside root jail!")
	}

	// 5. Symlink escape inside root jail (when OS permits symlink creation)
	symLink := filepath.Join(rootDir, "escape-link")
	if symErr := os.Symlink(outsideDir, symLink); symErr == nil {
		symPut, _ := http.NewRequest(http.MethodPut, meta.URL+"upload/escape-link/pwn2.txt", strings.NewReader("pwned"))
		symResp, dErr := http.DefaultClient.Do(symPut)
		if dErr != nil {
			t.Fatalf("PUT symlink escape: %v", dErr)
		}
		_ = symResp.Body.Close()
		if symResp.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403 on symlink escape upload, got %d", symResp.StatusCode)
		}

		symGet, dErr := http.Get(meta.URL + "escape-link/sensitive.txt")
		if dErr != nil {
			t.Fatalf("GET symlink escape: %v", dErr)
		}
		_ = symGet.Body.Close()
		if symGet.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403 on symlink escape GET, got %d", symGet.StatusCode)
		}
	}

	// 6. Test CLI command `saber fs --json` binds and emits metadata cleanly
	ctx, cancel := context.WithCancel(context.Background())
	root := cli.NewRootCmd()
	var outBuf, errBuf bytes.Buffer
	root.SetOut(&outBuf)
	root.SetErr(&errBuf)
	freePort := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	// Because `ln` is currently occupying `freePort`, `saber fs -p <freePort>` will auto-increment!
	root.SetArgs([]string{"fs", rootDir, "-p", freePort, "--lan", "--json"})

	done := make(chan error, 1)
	go func() {
		done <- root.ExecuteContext(ctx)
	}()
	time.Sleep(100 * time.Millisecond)
	cancel()
	if cErr := <-done; cErr != nil {
		t.Fatalf("saber fs --json failed: %v", cErr)
	}
	if !strings.Contains(outBuf.String(), `"url":`) || !strings.Contains(errBuf.String(), "Serving ") {
		t.Fatalf("unexpected saber fs outputs:\nstdout=%s\nstderr=%s", outBuf.String(), errBuf.String())
	}
}
