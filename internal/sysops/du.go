package sysops

import (
	"container/heap"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"github.com/bailicode/saber/internal/cli"
)

// DuDirEntry holds aggregated size metrics for a directory up to requested depth.
type DuDirEntry struct {
	Path      string  `json:"path"`
	Depth     int     `json:"depth"`
	SizeBytes uint64  `json:"size_bytes"`
	SizeHuman string  `json:"size_human"`
	Percent   float64 `json:"percent"`
	Files     uint64  `json:"files"`
}

// DuFileEntry holds size metrics for one of the Top-N largest individual files.
type DuFileEntry struct {
	Rank      int    `json:"rank"`
	Path      string `json:"path"`
	SizeBytes uint64 `json:"size_bytes"`
	SizeHuman string `json:"size_human"`
}

// DuReport holds the complete scan result for `saber du`.
type DuReport struct {
	Root          string        `json:"root"`
	TotalBytes    uint64        `json:"total_bytes"`
	TotalHuman    string        `json:"total_human"`
	TotalFiles    uint64        `json:"total_files"`
	TotalDirs     uint64        `json:"total_dirs"`
	SkippedErrors int           `json:"skipped_errors"`
	Directories   []DuDirEntry  `json:"directories"`
	TopFiles      []DuFileEntry `json:"top_files"`
}

type duScanOptions struct {
	maxDepth   int
	topN       int
	minSize    uint64
	exts       map[string]struct{}
	excludes   []string
	workers    int
	globalOpts *cli.GlobalOptions
	errW       io.Writer
}

// NewDuCmd constructs the `saber du` command.
func NewDuCmd(opts *cli.GlobalOptions) *cobra.Command {
	var (
		maxDepth   int
		topN       int
		minSizeRaw string
		extRaw     string
		excludeRaw string
	)

	cmd := &cobra.Command{
		Use:   "du [dir]",
		Short: "Fast concurrent directory size ranking and Top-N largest files scanner",
		Long:  "Scan directory disk usage concurrently while safely skipping symlinks, NTFS junctions/reparse points, and inaccessible paths.",
		Example: strings.Join([]string{
			"  saber du",
			"  saber du . --depth 2 --top 15",
			"  saber du /var/log --min-size 10MB --ext .log,.gz",
			"  saber du . --exclude node_modules,.git,dist --json",
		}, "\n"),
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if maxDepth < 0 {
				return cli.NewExitErrorf(cli.ExitUsage, "--depth must be >= 0, got %d", maxDepth)
			}
			if topN < 0 {
				return cli.NewExitErrorf(cli.ExitUsage, "--top must be >= 0, got %d", topN)
			}

			var minSize uint64
			if strings.TrimSpace(minSizeRaw) != "" {
				parsed, err := cli.ParseSize(minSizeRaw)
				if err != nil {
					return cli.NewExitErrorf(cli.ExitUsage, "invalid --min-size: %v", err)
				}
				minSize = uint64(parsed)
			}

			exts := parseExtensionsList(extRaw)
			excludes, err := parseExcludePatterns(excludeRaw)
			if err != nil {
				return cli.NewExitErrorf(cli.ExitUsage, "invalid --exclude pattern: %v", err)
			}

			targetDir := "."
			if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
				targetDir = args[0]
			}

			ctx := cmd.Context()
			if ctx == nil {
				ctx = context.Background()
			}

			workers := runtime.GOMAXPROCS(0) * 2
			if workers < 2 {
				workers = 2
			}

			errW := cmd.ErrOrStderr()
			report, err := scanDiskUsage(ctx, targetDir, duScanOptions{
				maxDepth:   maxDepth,
				topN:       topN,
				minSize:    minSize,
				exts:       exts,
				excludes:   excludes,
				workers:    workers,
				globalOpts: opts,
				errW:       errW,
			})
			if err != nil {
				return err
			}

			if report.SkippedErrors > 0 && (opts == nil || !opts.Quiet) {
				_, _ = fmt.Fprintf(errW, "Warning: skipped %d inaccessible path(s)\n", report.SkippedErrors)
			}

			out := cmd.OutOrStdout()
			if opts != nil && opts.JSON {
				return cli.WriteJSON(out, report)
			}
			return renderDuReport(out, report, topN)
		},
	}

	// Note: `-d` is reserved by the global persistent `-d/--debug` flag, so depth uses `-L` (like `tree -L`).
	cmd.Flags().IntVarP(&maxDepth, "depth", "L", 1, "Maximum subdirectory depth to rank")
	cmd.Flags().IntVar(&topN, "top", 10, "Number of largest individual files to list (0 to disable)")
	cmd.Flags().StringVar(&minSizeRaw, "min-size", "", "Minimum item size threshold (e.g. 10MB, 500KB)")
	cmd.Flags().StringVar(&extRaw, "ext", "", "Comma-separated file extensions filter (e.g. .log,.zip)")
	cmd.Flags().StringVar(&excludeRaw, "exclude", "", "Comma-separated directory/file names or globs to exclude")

	return cmd
}

func parseExtensionsList(raw string) map[string]struct{} {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	res := make(map[string]struct{})
	for _, item := range strings.Split(raw, ",") {
		ext := strings.ToLower(strings.TrimSpace(item))
		if ext == "" {
			continue
		}
		if !strings.HasPrefix(ext, ".") {
			ext = "." + ext
		}
		res[ext] = struct{}{}
	}
	if len(res) == 0 {
		return nil
	}
	return res
}

func parseExcludePatterns(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var res []string
	for _, item := range strings.Split(raw, ",") {
		pat := strings.TrimSpace(item)
		if pat == "" {
			continue
		}
		if _, err := filepath.Match(pat, "probe"); err != nil {
			return nil, fmt.Errorf("%q: %w", pat, err)
		}
		res = append(res, pat)
	}
	return res, nil
}

func matchesAnyExclude(name, relSlash string, patterns []string) bool {
	if len(patterns) == 0 {
		return false
	}
	lowerName := strings.ToLower(name)
	for _, pat := range patterns {
		if pat == name || (runtime.GOOS == "windows" && strings.ToLower(pat) == lowerName) {
			return true
		}
		if ok, _ := filepath.Match(pat, name); ok {
			return true
		}
		if ok, _ := filepath.Match(pat, relSlash); ok {
			return true
		}
		if runtime.GOOS == "windows" {
			lpat := strings.ToLower(pat)
			if ok, _ := filepath.Match(lpat, lowerName); ok {
				return true
			}
			if ok, _ := filepath.Match(lpat, strings.ToLower(relSlash)); ok {
				return true
			}
		}
	}
	return false
}

type dirAgg struct {
	depth int
	bytes uint64
	files uint64
}

type duDirTask struct {
	absPath   string
	relSlash  string
	depth     int
	ancestors []string
}

type fileHeapItem struct {
	path string
	size uint64
}

// topFileMinHeap maintains the Top-N largest files with the smallest kept item at index 0.
type topFileMinHeap []fileHeapItem

func (h topFileMinHeap) Len() int { return len(h) }
func (h topFileMinHeap) Less(i, j int) bool {
	if h[i].size != h[j].size {
		return h[i].size < h[j].size
	}
	return h[i].path > h[j].path
}
func (h topFileMinHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *topFileMinHeap) Push(x any)   { *h = append(*h, x.(fileHeapItem)) }
func (h *topFileMinHeap) Pop() any {
	old := *h
	n := len(old)
	item := old[n-1]
	*h = old[:n-1]
	return item
}

func pushTopFile(h *topFileMinHeap, maxCap int, item fileHeapItem) {
	if maxCap <= 0 {
		return
	}
	if h.Len() < maxCap {
		heap.Push(h, item)
		return
	}
	top := (*h)[0]
	if item.size > top.size || (item.size == top.size && item.path < top.path) {
		(*h)[0] = item
		heap.Fix(h, 0)
	}
}

func scanDiskUsage(ctx context.Context, targetPath string, cfg duScanOptions) (DuReport, error) {
	cleanRoot := filepath.Clean(targetPath)
	rootInfo, err := os.Lstat(cleanRoot)
	if err != nil {
		return DuReport{}, cli.NewExitErrorf(cli.ExitError, "cannot access %q: %v", targetPath, err)
	}

	// Single regular file case.
	if !rootInfo.IsDir() {
		if rootInfo.Mode()&os.ModeSymlink != 0 || isReparseFileInfo(cleanRoot, rootInfo) {
			return DuReport{
				Root:        cleanRoot,
				TotalHuman:  cli.FormatBytes(0),
				Directories: []DuDirEntry{},
				TopFiles:    []DuFileEntry{},
			}, nil
		}
		sz := uint64(0)
		if rootInfo.Size() > 0 {
			sz = uint64(rootInfo.Size())
		}
		if len(cfg.exts) > 0 {
			ext := strings.ToLower(filepath.Ext(rootInfo.Name()))
			if _, ok := cfg.exts[ext]; !ok {
				sz = 0
			}
		}
		var top []DuFileEntry
		if cfg.topN > 0 && sz >= cfg.minSize && (len(cfg.exts) == 0 || sz > 0) {
			top = []DuFileEntry{{
				Rank:      1,
				Path:      filepath.ToSlash(cleanRoot),
				SizeBytes: sz,
				SizeHuman: cli.FormatBytes(sz),
			}}
		} else {
			top = []DuFileEntry{}
		}
		return DuReport{
			Root:       cleanRoot,
			TotalBytes: sz,
			TotalHuman: cli.FormatBytes(sz),
			TotalFiles: 1,
			Directories: []DuDirEntry{{
				Path:      filepath.ToSlash(cleanRoot),
				Depth:     0,
				SizeBytes: sz,
				SizeHuman: cli.FormatBytes(sz),
				Percent:   100,
				Files:     1,
			}},
			TopFiles: top,
		}, nil
	}

	if rootInfo.Mode()&os.ModeSymlink != 0 || isReparseFileInfo(cleanRoot, rootInfo) {
		return DuReport{
			Root:        cleanRoot,
			TotalHuman:  cli.FormatBytes(0),
			Directories: []DuDirEntry{},
			TopFiles:    []DuFileEntry{},
		}, nil
	}

	var (
		mu            sync.Mutex
		cond          = sync.NewCond(&mu)
		stack         = []duDirTask{{absPath: cleanRoot, relSlash: ".", depth: 0, ancestors: []string{"."}}}
		pending       = 1
		dirMap        = map[string]*dirAgg{".": {depth: 0}}
		minHeap       topFileMinHeap
		totalFiles    uint64
		totalDirs     uint64 = 1
		skippedErrors int
	)
	heap.Init(&minHeap)

	// Wake waiting workers promptly if context gets canceled.
	doneWatch := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			mu.Lock()
			cond.Broadcast()
			mu.Unlock()
		case <-doneWatch:
		}
	}()
	defer close(doneWatch)

	var wg sync.WaitGroup
	for w := 0; w < cfg.workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				for len(stack) == 0 && pending > 0 && ctx.Err() == nil {
					cond.Wait()
				}
				if ctx.Err() != nil || (len(stack) == 0 && pending == 0) {
					mu.Unlock()
					return
				}
				idx := len(stack) - 1
				task := stack[idx]
				stack = stack[:idx]
				mu.Unlock()

				entries, readErr := os.ReadDir(task.absPath)
				if readErr != nil {
					cfg.globalOpts.Debugf(cfg.errW, "du skip dir %s: %v", task.absPath, readErr)
					mu.Lock()
					skippedErrors++
					pending--
					if pending == 0 {
						cond.Broadcast()
					}
					mu.Unlock()
					continue
				}

				var (
					childTasks []duDirTask
					localBytes uint64
					localFiles uint64
					localCands []fileHeapItem
					localErrs  int
				)

				for _, entry := range entries {
					name := entry.Name()
					var childRel string
					if task.relSlash == "." {
						childRel = name
					} else {
						childRel = task.relSlash + "/" + name
					}

					if matchesAnyExclude(name, childRel, cfg.excludes) {
						continue
					}

					// Fast symlink check without extra syscall.
					if entry.Type()&os.ModeSymlink != 0 {
						continue
					}

					childAbs := filepath.Join(task.absPath, name)
					fi, infoErr := entry.Info()
					if infoErr != nil {
						cfg.globalOpts.Debugf(cfg.errW, "du skip stat %s: %v", childAbs, infoErr)
						localErrs++
						continue
					}
					if fi.Mode()&os.ModeSymlink != 0 || isReparseFileInfo(childAbs, fi) {
						continue
					}

					if fi.IsDir() {
						childDepth := task.depth + 1
						anc := task.ancestors
						if childDepth <= cfg.maxDepth {
							nextAnc := make([]string, len(task.ancestors)+1)
							copy(nextAnc, task.ancestors)
							nextAnc[len(task.ancestors)] = childRel
							anc = nextAnc
						}
						childTasks = append(childTasks, duDirTask{
							absPath:   childAbs,
							relSlash:  childRel,
							depth:     childDepth,
							ancestors: anc,
						})
						continue
					}

					if !fi.Mode().IsRegular() {
						continue
					}

					if len(cfg.exts) > 0 {
						ext := strings.ToLower(filepath.Ext(name))
						if _, ok := cfg.exts[ext]; !ok {
							continue
						}
					}

					var sz uint64
					if fi.Size() > 0 {
						sz = uint64(fi.Size())
					}
					localBytes += sz
					localFiles++

					if cfg.topN > 0 && sz >= cfg.minSize {
						localCands = append(localCands, fileHeapItem{
							path: childRel,
							size: sz,
						})
					}
				}

				mu.Lock()
				skippedErrors += localErrs
				totalFiles += localFiles
				totalDirs += uint64(len(childTasks))

				if task.depth <= cfg.maxDepth {
					if _, exists := dirMap[task.relSlash]; !exists {
						dirMap[task.relSlash] = &dirAgg{depth: task.depth}
					}
				}
				for dIdx, ancKey := range task.ancestors {
					agg, exists := dirMap[ancKey]
					if !exists {
						agg = &dirAgg{depth: dIdx}
						dirMap[ancKey] = agg
					}
					agg.bytes += localBytes
					agg.files += localFiles
				}
				for _, child := range childTasks {
					if child.depth <= cfg.maxDepth {
						if _, exists := dirMap[child.relSlash]; !exists {
							dirMap[child.relSlash] = &dirAgg{depth: child.depth}
						}
					}
				}
				for _, cand := range localCands {
					pushTopFile(&minHeap, cfg.topN, cand)
				}

				pending += len(childTasks) - 1
				if len(childTasks) > 0 {
					stack = append(stack, childTasks...)
					cond.Broadcast()
				} else if pending == 0 {
					cond.Broadcast()
				}
				mu.Unlock()
			}
		}()
	}

	wg.Wait()
	if err := ctx.Err(); err != nil {
		return DuReport{}, cli.NewExitErrorf(cli.ExitCanceled, "scan interrupted: %v", err)
	}

	rootAgg := dirMap["."]
	var totalBytes uint64
	if rootAgg != nil {
		totalBytes = rootAgg.bytes
	}

	dirs := make([]DuDirEntry, 0, len(dirMap))
	for rel, agg := range dirMap {
		if rel != "." && cfg.minSize > 0 && agg.bytes < cfg.minSize {
			continue
		}
		var pct float64
		if totalBytes > 0 {
			pct = clampPercent(float64(agg.bytes) * 100 / float64(totalBytes))
		} else if rel == "." {
			pct = 100
		}
		dirs = append(dirs, DuDirEntry{
			Path:      rel,
			Depth:     agg.depth,
			SizeBytes: agg.bytes,
			SizeHuman: cli.FormatBytes(agg.bytes),
			Percent:   pct,
			Files:     agg.files,
		})
	}

	sort.Slice(dirs, func(i, j int) bool {
		if dirs[i].Path == "." {
			return true
		}
		if dirs[j].Path == "." {
			return false
		}
		if dirs[i].SizeBytes != dirs[j].SizeBytes {
			return dirs[i].SizeBytes > dirs[j].SizeBytes
		}
		return dirs[i].Path < dirs[j].Path
	})

	topFiles := make([]DuFileEntry, minHeap.Len())
	for i := len(topFiles) - 1; i >= 0; i-- {
		it := heap.Pop(&minHeap).(fileHeapItem)
		topFiles[i] = DuFileEntry{
			Rank:      i + 1,
			Path:      it.path,
			SizeBytes: it.size,
			SizeHuman: cli.FormatBytes(it.size),
		}
	}

	return DuReport{
		Root:          cleanRoot,
		TotalBytes:    totalBytes,
		TotalHuman:    cli.FormatBytes(totalBytes),
		TotalFiles:    totalFiles,
		TotalDirs:     totalDirs,
		SkippedErrors: skippedErrors,
		Directories:   dirs,
		TopFiles:      topFiles,
	}, nil
}

func renderDuReport(out io.Writer, report DuReport, topN int) error {
	dt := cli.NewTable("SIZE", "USE%", "FILES", "PATH")
	for _, d := range report.Directories {
		dt.AddRow(
			d.SizeHuman,
			fmt.Sprintf("%.1f%%", d.Percent),
			strconv.FormatUint(d.Files, 10),
			d.Path,
		)
	}
	if err := dt.Render(out); err != nil {
		return err
	}

	if topN <= 0 || len(report.TopFiles) == 0 {
		return nil
	}
	if _, err := io.WriteString(out, "\n"); err != nil {
		return err
	}

	ft := cli.NewTable("RANK", "SIZE", "FILE")
	for _, f := range report.TopFiles {
		ft.AddRow(
			fmt.Sprintf("#%d", f.Rank),
			f.SizeHuman,
			f.Path,
		)
	}
	return ft.Render(out)
}
