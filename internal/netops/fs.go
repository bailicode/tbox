package netops

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/bailicode/saber/internal/cli"
	"github.com/spf13/cobra"
)

const maxFSPortAutoIncrement = 100

// FSOptions configures a pure-CLI HTTP directory server instance.
type FSOptions struct {
	RootDir    string
	Host       string
	Port       int
	StrictPort bool
	LAN        bool
	Auth       string
	Upload     bool
	GlobalOpts *cli.GlobalOptions
	ErrWriter  io.Writer
}

// FSServerMetadata describes the bound HTTP directory server instance.
type FSServerMetadata struct {
	Root    string   `json:"root"`
	Listen  string   `json:"listen"`
	URL     string   `json:"url"`
	LANURLs []string `json:"lan_urls,omitempty"`
	Upload  bool     `json:"upload"`
	Auth    bool     `json:"auth"`
}

// FSUploadItem records a single uploaded file saved inside the root jail.
type FSUploadItem struct {
	SavedAs string `json:"saved_as"`
	Bytes   int64  `json:"bytes"`
}

// NewFSCmd constructs the `saber fs` command.
func NewFSCmd(opts *cli.GlobalOptions) *cobra.Command {
	var (
		port       int
		strictPort bool
		host       string
		lan        bool
		auth       string
		upload     bool
	)

	cmd := &cobra.Command{
		Use:   "fs [dir]",
		Short: "Serve a local directory over pure-CLI HTTP with optional Basic Auth and CLI upload",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "."
			if len(args) == 1 {
				dir = args[0]
			}

			srv, ln, meta, err := NewFSServer(FSOptions{
				RootDir:    dir,
				Host:       host,
				Port:       port,
				StrictPort: strictPort,
				LAN:        lan,
				Auth:       auth,
				Upload:     upload,
				GlobalOpts: opts,
				ErrWriter:  cmd.ErrOrStderr(),
			})
			if err != nil {
				return err
			}

			errW := cmd.ErrOrStderr()
			if opts.JSON {
				if err := cli.WriteJSON(cmd.OutOrStdout(), meta); err != nil {
					_ = ln.Close()
					return err
				}
			}
			if !opts.Quiet {
				_, _ = fmt.Fprintf(errW, "Serving %s on %s\n", meta.Root, meta.URL)
				for _, u := range meta.LANURLs {
					_, _ = fmt.Fprintf(errW, "LAN:     %s\n", u)
				}
				if meta.Upload {
					_, _ = fmt.Fprintf(errW, "Upload:  curl -F \"file=@local.bin\" %supload  (or curl -T local.bin %supload/)\n", meta.URL, meta.URL)
				}
			}

			baseCtx := cmd.Context()
			if baseCtx == nil {
				baseCtx = context.Background()
			}
			ctx, stop := signal.NotifyContext(baseCtx, os.Interrupt, syscall.SIGTERM)
			defer stop()

			errCh := make(chan error, 1)
			go func() {
				if sErr := srv.Serve(ln); sErr != nil && !errors.Is(sErr, http.ErrServerClosed) {
					errCh <- sErr
					return
				}
				errCh <- nil
			}()

			select {
			case <-ctx.Done():
				shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				_ = srv.Shutdown(shutCtx)
				<-errCh
				return nil
			case sErr := <-errCh:
				if sErr != nil {
					return cli.NewExitErrorf(cli.ExitError, "HTTP file server failed: %v", sErr)
				}
				return nil
			}
		},
	}

	f := cmd.Flags()
	f.IntVarP(&port, "port", "p", 7000, "Preferred listen port (auto-increments up to 100 ports unless --strict-port)")
	f.BoolVar(&strictPort, "strict-port", false, "Fail with conflict exit code if preferred port is busy")
	f.StringVar(&host, "host", "127.0.0.1", "Bind host address")
	f.BoolVar(&lan, "lan", false, "Bind 0.0.0.0 and print LAN URLs on stderr")
	f.StringVar(&auth, "auth", "", "Enable HTTP Basic Auth ('user:pass')")
	f.BoolVar(&upload, "upload", false, "Enable POST /upload and PUT /upload/<name> file uploads")
	return cmd
}

type fsHandler struct {
	rootReal   string
	fileServer http.Handler
	upload     bool
	hasAuth    bool
	userHash   [32]byte
	passHash   [32]byte
	opts       *cli.GlobalOptions
	errW       io.Writer
}

// NewFSServer validates options, binds a listener (with port auto-increment when enabled), and returns the ready server.
func NewFSServer(cfg FSOptions) (*http.Server, net.Listener, *FSServerMetadata, error) {
	if cfg.Port < 0 || cfg.Port > 65535 {
		return nil, nil, nil, cli.NewExitErrorf(cli.ExitUsage, "invalid --port %d (must be 0..65535)", cfg.Port)
	}

	var (
		hasAuth  bool
		userHash [32]byte
		passHash [32]byte
	)
	if cfg.Auth != "" {
		colon := strings.IndexByte(cfg.Auth, ':')
		if colon <= 0 {
			return nil, nil, nil, cli.NewExitErrorf(cli.ExitUsage, "invalid --auth format (expected 'user:pass')")
		}
		user := cfg.Auth[:colon]
		pass := cfg.Auth[colon+1:]
		hasAuth = true
		userHash = sha256.Sum256([]byte(user))
		passHash = sha256.Sum256([]byte(pass))
	}

	absRoot, err := filepath.Abs(cfg.RootDir)
	if err != nil {
		return nil, nil, nil, cli.NewExitErrorf(cli.ExitError, "invalid directory %q: %v", cfg.RootDir, err)
	}
	info, err := os.Stat(absRoot)
	if err != nil {
		return nil, nil, nil, cli.NewExitErrorf(cli.ExitError, "cannot access directory %q: %v", cfg.RootDir, err)
	}
	if !info.IsDir() {
		return nil, nil, nil, cli.NewExitErrorf(cli.ExitUsage, "%q is not a directory", cfg.RootDir)
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return nil, nil, nil, cli.NewExitErrorf(cli.ExitError, "failed to resolve directory %q: %v", cfg.RootDir, err)
	}

	bindHost := strings.TrimSpace(cfg.Host)
	if cfg.LAN {
		bindHost = "0.0.0.0"
	} else if bindHost == "" {
		bindHost = "127.0.0.1"
	}

	ln, boundPort, err := bindFSListener(bindHost, cfg.Port, cfg.StrictPort)
	if err != nil {
		return nil, nil, nil, err
	}

	errW := cfg.ErrWriter
	if errW == nil {
		errW = io.Discard
	}

	h := &fsHandler{
		rootReal:   realRoot,
		fileServer: http.FileServer(http.Dir(realRoot)),
		upload:     cfg.Upload,
		hasAuth:    hasAuth,
		userHash:   userHash,
		passHash:   passHash,
		opts:       cfg.GlobalOpts,
		errW:       errW,
	}

	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
	}

	displayHost := bindHost
	if displayHost == "0.0.0.0" || displayHost == "" {
		displayHost = "127.0.0.1"
	} else if displayHost == "::" {
		displayHost = "::1"
	}
	localURL := fmt.Sprintf("http://%s/", net.JoinHostPort(displayHost, strconv.Itoa(boundPort)))

	var lanURLs []string
	if cfg.LAN || bindHost == "0.0.0.0" || bindHost == "::" {
		for _, ip := range PrimaryPhysicalLANIPv4s() {
			lanURLs = append(lanURLs, fmt.Sprintf("http://%s/", net.JoinHostPort(ip, strconv.Itoa(boundPort))))
		}
	}

	meta := &FSServerMetadata{
		Root:    realRoot,
		Listen:  ln.Addr().String(),
		URL:     localURL,
		LANURLs: lanURLs,
		Upload:  cfg.Upload,
		Auth:    hasAuth,
	}
	return srv, ln, meta, nil
}

func bindFSListener(host string, preferredPort int, strict bool) (net.Listener, int, error) {
	maxAttempts := maxFSPortAutoIncrement
	if strict || preferredPort == 0 {
		maxAttempts = 1
	}

	var lastErr error
	for offset := 0; offset < maxAttempts; offset++ {
		candidatePort := preferredPort + offset
		if candidatePort > 65535 {
			break
		}
		addr := net.JoinHostPort(host, strconv.Itoa(candidatePort))
		ln, err := net.Listen("tcp", addr)
		if err == nil {
			tcpAddr, _ := ln.Addr().(*net.TCPAddr)
			actualPort := candidatePort
			if tcpAddr != nil {
				actualPort = tcpAddr.Port
			}
			return ln, actualPort, nil
		}
		lastErr = err
		if !isAddressInUseError(err) {
			return nil, 0, cli.NewExitErrorf(cli.ExitError, "failed to bind %s: %v", addr, err)
		}
	}

	return nil, 0, cli.NewExitErrorf(cli.ExitConflict, "port %d is already in use: %v", preferredPort, lastErr)
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	n, err := r.ResponseWriter.Write(b)
	r.bytes += int64(n)
	return n, err
}

func (h *fsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
	defer func() {
		if h.opts == nil || !h.opts.Quiet {
			_, _ = fmt.Fprintf(
				h.errW,
				"%s %s %d %dB %s (%s)\n",
				r.Method,
				r.URL.Path,
				rec.status,
				rec.bytes,
				time.Since(start).Round(100*time.Microsecond),
				r.RemoteAddr,
			)
		}
	}()

	if h.hasAuth && !h.verifyBasicAuth(r) {
		rec.Header().Set("WWW-Authenticate", `Basic realm="saber"`)
		http.Error(rec, "Unauthorized", http.StatusUnauthorized)
		return
	}

	if hasTraversalSegment(r.URL.EscapedPath()) || hasTraversalSegment(r.URL.Path) {
		http.Error(rec, "Forbidden: path traversal rejected", http.StatusBadRequest)
		return
	}

	switch r.Method {
	case http.MethodGet, http.MethodHead:
		h.handleStaticGet(rec, r)
	case http.MethodPost:
		if !h.upload {
			http.Error(rec, "Method Not Allowed (pass --upload to enable uploads)", http.StatusMethodNotAllowed)
			return
		}
		h.handleMultipartUpload(rec, r)
	case http.MethodPut:
		if !h.upload {
			http.Error(rec, "Method Not Allowed (pass --upload to enable uploads)", http.StatusMethodNotAllowed)
			return
		}
		h.handlePutUpload(rec, r)
	default:
		http.Error(rec, "Method Not Allowed", http.StatusMethodNotAllowed)
	}
}

func (h *fsHandler) verifyBasicAuth(r *http.Request) bool {
	user, pass, ok := r.BasicAuth()
	if !ok {
		return false
	}
	uSum := sha256.Sum256([]byte(user))
	pSum := sha256.Sum256([]byte(pass))
	uMatch := subtle.ConstantTimeCompare(uSum[:], h.userHash[:])
	pMatch := subtle.ConstantTimeCompare(pSum[:], h.passHash[:])
	return (uMatch & pMatch) == 1
}

func (h *fsHandler) handleStaticGet(w http.ResponseWriter, r *http.Request) {
	relClean := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	targetPath, err := h.resolveInsideRoot(relClean, true)
	if err != nil {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	_ = targetPath
	h.fileServer.ServeHTTP(w, r)
}

func (h *fsHandler) handleMultipartUpload(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/upload" && !strings.HasPrefix(r.URL.Path, "/upload/") {
		http.Error(w, "Not Found (POST multipart uploads to /upload)", http.StatusNotFound)
		return
	}

	subDir := strings.Trim(strings.TrimPrefix(r.URL.Path, "/upload"), "/")
	destDir, err := h.resolveInsideRoot(subDir, false)
	if err != nil {
		http.Error(w, "Forbidden: invalid upload directory", http.StatusForbidden)
		return
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		http.Error(w, "Failed to create destination directory", http.StatusInternalServerError)
		return
	}

	mr, err := r.MultipartReader()
	if err != nil {
		http.Error(w, "Bad Request: expected multipart/form-data", http.StatusBadRequest)
		return
	}

	var saved []FSUploadItem
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			http.Error(w, fmt.Sprintf("Multipart read error: %v", err), http.StatusBadRequest)
			return
		}

		rawFilename, hasFile := extractRawDispositionFilename(part.Header.Get("Content-Disposition"))
		if !hasFile {
			_ = part.Close()
			continue
		}
		cleanName, err := validateUploadFileName(rawFilename)
		if err != nil {
			_ = part.Close()
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		item, saveErr := h.saveStreamWithCollisionRename(destDir, cleanName, part)
		_ = part.Close()
		if saveErr != nil {
			http.Error(w, fmt.Sprintf("Upload failed: %v", saveErr), http.StatusInternalServerError)
			return
		}
		saved = append(saved, item)
	}

	if len(saved) == 0 {
		http.Error(w, "Bad Request: no file part found in multipart upload", http.StatusBadRequest)
		return
	}

	writeUploadResponse(w, r, saved)
}

func (h *fsHandler) handlePutUpload(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.URL.Path, "/upload/") {
		http.Error(w, "Not Found (PUT uploads to /upload/<filename>)", http.StatusNotFound)
		return
	}

	relRaw := strings.TrimPrefix(r.URL.Path, "/upload/")
	relRaw = strings.TrimPrefix(relRaw, "/")
	if relRaw == "" || strings.HasSuffix(relRaw, "/") {
		http.Error(w, "Bad Request: missing target filename in PUT /upload/<name>", http.StatusBadRequest)
		return
	}
	if hasTraversalSegment(relRaw) {
		http.Error(w, "Bad Request: invalid upload path", http.StatusBadRequest)
		return
	}

	dirPart := path.Dir(relRaw)
	if dirPart == "." {
		dirPart = ""
	}
	filePart := path.Base(relRaw)

	cleanName, err := validateUploadFileName(filePart)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	destDir, err := h.resolveInsideRoot(dirPart, false)
	if err != nil {
		http.Error(w, "Forbidden: path escapes root directory", http.StatusForbidden)
		return
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		http.Error(w, "Failed to create destination directory", http.StatusInternalServerError)
		return
	}

	defer r.Body.Close()
	item, err := h.saveStreamWithCollisionRename(destDir, cleanName, r.Body)
	if err != nil {
		http.Error(w, fmt.Sprintf("Upload failed: %v", err), http.StatusInternalServerError)
		return
	}

	writeUploadResponse(w, r, []FSUploadItem{item})
}

func (h *fsHandler) saveStreamWithCollisionRename(destDir, cleanName string, src io.Reader) (FSUploadItem, error) {
	// Re-verify destDir after creation so no intermediate symlink can escape rootReal.
	evalDir, err := filepath.EvalSymlinks(destDir)
	if err != nil || !isPathWithinRoot(h.rootReal, evalDir) {
		return FSUploadItem{}, errors.New("destination escapes root jail")
	}

	stem, ext := splitStemAndExt(cleanName)
	var (
		file       *os.File
		chosenPath string
	)

	for attempt := 0; attempt < 10000; attempt++ {
		candidateName := cleanName
		if attempt > 0 {
			candidateName = fmt.Sprintf("%s_%d%s", stem, attempt, ext)
		}
		fullPath := filepath.Join(evalDir, candidateName)
		if !isPathWithinRoot(h.rootReal, fullPath) {
			return FSUploadItem{}, errors.New("target filename escapes root jail")
		}
		f, openErr := os.OpenFile(fullPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if openErr != nil {
			if os.IsExist(openErr) {
				continue
			}
			return FSUploadItem{}, openErr
		}
		file = f
		chosenPath = fullPath
		break
	}
	if file == nil {
		return FSUploadItem{}, errors.New("too many filename collisions")
	}

	n, copyErr := io.Copy(file, src)
	closeErr := file.Close()
	if copyErr != nil {
		_ = os.Remove(chosenPath)
		return FSUploadItem{}, copyErr
	}
	if closeErr != nil {
		_ = os.Remove(chosenPath)
		return FSUploadItem{}, closeErr
	}

	relSaved, err := filepath.Rel(h.rootReal, chosenPath)
	if err != nil {
		relSaved = filepath.Base(chosenPath)
	}
	return FSUploadItem{
		SavedAs: filepath.ToSlash(relSaved),
		Bytes:   n,
	}, nil
}

func (h *fsHandler) resolveInsideRoot(relSlashPath string, verifyTargetIfExists bool) (string, error) {
	if strings.ContainsRune(relSlashPath, '\x00') || strings.ContainsRune(relSlashPath, '\\') || strings.ContainsRune(relSlashPath, ':') {
		return "", errors.New("invalid path characters")
	}
	if hasTraversalSegment(relSlashPath) {
		return "", errors.New("traversal segment rejected")
	}

	var joined string
	if relSlashPath == "" || relSlashPath == "." {
		joined = h.rootReal
	} else {
		joined = filepath.Join(h.rootReal, filepath.FromSlash(relSlashPath))
	}
	if !isPathWithinRoot(h.rootReal, joined) {
		return "", errors.New("escaped root directory")
	}

	// Walk up to deepest existing ancestor and verify real symlink target stays within rootReal.
	probe := joined
	for {
		if _, err := os.Lstat(probe); err == nil {
			evalProbe, evalErr := filepath.EvalSymlinks(probe)
			if evalErr != nil {
				return "", evalErr
			}
			if !isPathWithinRoot(h.rootReal, evalProbe) {
				return "", errors.New("symlink escapes root directory")
			}
			break
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			break
		}
		probe = parent
	}

	if verifyTargetIfExists {
		if _, err := os.Stat(joined); err == nil {
			evalTarget, evalErr := filepath.EvalSymlinks(joined)
			if evalErr != nil || !isPathWithinRoot(h.rootReal, evalTarget) {
				return "", errors.New("target escapes root directory")
			}
		}
	}
	return joined, nil
}

func isPathWithinRoot(rootReal, target string) bool {
	rel, err := filepath.Rel(rootReal, target)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func hasTraversalSegment(rawPath string) bool {
	if rawPath == "" {
		return false
	}
	if strings.ContainsRune(rawPath, '\x00') || strings.ContainsRune(rawPath, '\\') {
		return true
	}
	decoded, err := url.PathUnescape(rawPath)
	if err != nil {
		return true
	}
	if strings.ContainsRune(decoded, '\x00') || strings.ContainsRune(decoded, '\\') {
		return true
	}
	for _, candidate := range []string{rawPath, decoded} {
		for _, seg := range strings.Split(candidate, "/") {
			if seg == ".." || seg == "." {
				return true
			}
		}
	}
	return false
}

func extractRawDispositionFilename(headerVal string) (string, bool) {
	if headerVal == "" {
		return "", false
	}
	_, params, err := mime.ParseMediaType(headerVal)
	if err != nil {
		return "", false
	}
	fn, ok := params["filename"]
	return fn, ok
}

func validateUploadFileName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", errors.New("Bad Request: empty upload filename")
	}
	if name == "." || name == ".." ||
		strings.ContainsAny(name, `/\:`+"\x00") {
		return "", fmt.Errorf("Bad Request: invalid upload filename %q", raw)
	}
	return name, nil
}

func splitStemAndExt(filename string) (string, string) {
	ext := filepath.Ext(filename)
	// Keep dotfiles like ".env" intact as stem=".env", ext=""
	if ext == filename {
		return filename, ""
	}
	return strings.TrimSuffix(filename, ext), ext
}

func writeUploadResponse(w http.ResponseWriter, r *http.Request, items []FSUploadItem) {
	if strings.Contains(strings.ToLower(r.Header.Get("Accept")), "application/json") {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = cli.WriteJSON(w, struct {
			OK    bool           `json:"ok"`
			Files []FSUploadItem `json:"files"`
		}{
			OK:    true,
			Files: items,
		})
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	for _, it := range items {
		_, _ = fmt.Fprintf(w, "uploaded %s (%d bytes)\n", it.SavedAs, it.Bytes)
	}
}
