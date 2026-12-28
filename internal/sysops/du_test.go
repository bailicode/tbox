package sysops

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/bailicode/saber/internal/cli"
)

func writeSizedFile(t *testing.T, path string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll(%s): %v", path, err)
	}
	data := bytes.Repeat([]byte("x"), size)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("WriteFile(%s): %v", path, err)
	}
}

func TestDuDepthTopNFiltersAndJSON(t *testing.T) {
	rootDir := t.TempDir()

	// Build fixture hierarchy:
	//   a/one.log         (4096 B)
	//   a/deep/two.zip    (8192 B)
	//   b/three.txt       (1024 B)
	//   b/four.log        (2048 B)
	//   node_modules/x.js (16384 B) -- excluded via --exclude
	writeSizedFile(t, filepath.Join(rootDir, "a", "one.log"), 4096)
	writeSizedFile(t, filepath.Join(rootDir, "a", "deep", "two.zip"), 8192)
	writeSizedFile(t, filepath.Join(rootDir, "b", "three.txt"), 1024)
	writeSizedFile(t, filepath.Join(rootDir, "b", "four.log"), 2048)
	writeSizedFile(t, filepath.Join(rootDir, "node_modules", "x.js"), 16384)

	// 1. JSON scan excluding node_modules, depth=1, top=2
	root := cli.NewRootCmd()
	var outBuf, errBuf bytes.Buffer
	root.SetOut(&outBuf)
	root.SetErr(&errBuf)
	root.SetArgs([]string{"du", rootDir, "--depth", "1", "--top", "2", "--exclude", "node_modules", "--json"})
	if err := root.Execute(); err != nil {
		t.Fatalf("saber du --json failed: %v", err)
	}

	var rep DuReport
	if err := json.Unmarshal(outBuf.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal du json: %v\n%s", err, outBuf.String())
	}
	const wantTotal = 4096 + 8192 + 1024 + 2048
	if rep.TotalBytes != wantTotal || rep.TotalFiles != 4 {
		t.Fatalf("TotalBytes=%d TotalFiles=%d, want %d and 4", rep.TotalBytes, rep.TotalFiles, wantTotal)
	}
	if len(rep.Directories) != 3 { // ".", "a", "b"
		t.Fatalf("len(Directories) = %d, want 3: %+v", len(rep.Directories), rep.Directories)
	}
	if rep.Directories[0].Path != "." || rep.Directories[1].Path != "a" || rep.Directories[1].SizeBytes != 12288 {
		t.Fatalf("unexpected directory ranking: %+v", rep.Directories)
	}
	if len(rep.TopFiles) != 2 || rep.TopFiles[0].Path != "a/deep/two.zip" || rep.TopFiles[1].Path != "a/one.log" {
		t.Fatalf("unexpected TopFiles: %+v", rep.TopFiles)
	}

	// 2. --ext .log and --min-size 3KB filter
	rootExt := cli.NewRootCmd()
	outBuf.Reset()
	rootExt.SetOut(&outBuf)
	rootExt.SetErr(&errBuf)
	rootExt.SetArgs([]string{"du", rootDir, "--ext", "log", "--min-size", "3KB", "--exclude", "node_modules", "--json"})
	if err := rootExt.Execute(); err != nil {
		t.Fatalf("saber du --ext --min-size failed: %v", err)
	}
	var repExt DuReport
	if err := json.Unmarshal(outBuf.Bytes(), &repExt); err != nil {
		t.Fatalf("unmarshal du --ext json: %v", err)
	}
	// Total .log bytes = 4096 + 2048 = 6144; only a/one.log (4096 >= 3072) qualifies for TopFiles & subdirs >= 3KB
	if repExt.TotalBytes != 6144 {
		t.Fatalf("repExt.TotalBytes = %d, want 6144", repExt.TotalBytes)
	}
	if len(repExt.TopFiles) != 1 || repExt.TopFiles[0].Path != "a/one.log" {
		t.Fatalf("unexpected repExt.TopFiles: %+v", repExt.TopFiles)
	}
	for _, d := range repExt.Directories {
		if d.Path == "b" {
			t.Fatalf("expected subdir 'b' (2KB < 3KB) to be filtered out by --min-size, got %+v", repExt.Directories)
		}
	}

	// 3. Plain-text table output
	rootTxt := cli.NewRootCmd()
	outBuf.Reset()
	rootTxt.SetOut(&outBuf)
	rootTxt.SetErr(&errBuf)
	rootTxt.SetArgs([]string{"du", rootDir, "-L", "2", "--top", "3", "--exclude", "node_modules"})
	if err := rootTxt.Execute(); err != nil {
		t.Fatalf("saber du text failed: %v", err)
	}
	txt := outBuf.String()
	for _, want := range []string{"SIZE", "USE%", "FILES", "PATH", "a/deep", "RANK", "a/deep/two.zip"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("du text output missing %q:\n%s", want, txt)
		}
	}

	// 4. Bad arguments -> ExitUsage (2)
	for _, bad := range [][]string{
		{"du", rootDir, "--depth", "-1"},
		{"du", rootDir, "--top", "-2"},
		{"du", rootDir, "--min-size", "not-a-size"},
		{"du", rootDir, "--exclude", "[badglob"},
	} {
		r := cli.NewRootCmd()
		r.SetOut(&bytes.Buffer{})
		r.SetErr(&bytes.Buffer{})
		r.SetArgs(bad)
		if got := cli.ExitCode(r.Execute()); got != cli.ExitUsage {
			t.Fatalf("args %v: ExitCode = %d, want %d", bad, got, cli.ExitUsage)
		}
	}
}

func TestDuSkipsSymlinksAndWindowsJunctionLoops(t *testing.T) {
	rootDir := t.TempDir()
	realSub := filepath.Join(rootDir, "real")
	writeSizedFile(t, filepath.Join(realSub, "payload.bin"), 5000)

	createdLink := false

	// Attempt standard symlink loop pointing back to rootDir.
	symlinkLoop := filepath.Join(realSub, "sym_loop")
	if err := os.Symlink(rootDir, symlinkLoop); err == nil {
		createdLink = true
	}

	// On Windows, also create a real NTFS directory junction pointing back to rootDir (requires no admin rights).
	if runtime.GOOS == "windows" {
		junctionLoop := filepath.Join(realSub, "junction_loop")
		mklink := exec.Command("cmd.exe", "/C", "mklink", "/J", junctionLoop, rootDir)
		if out, err := mklink.CombinedOutput(); err != nil {
			t.Fatalf("mklink /J failed: %v (%s)", err, string(out))
		}
		t.Cleanup(func() {
			// Remove the junction directory entry itself without touching rootDir contents.
			_ = os.Remove(junctionLoop)
		})
		createdLink = true
	}

	if !createdLink {
		t.Skip("neither symlink nor junction could be created in this environment")
	}

	root := cli.NewRootCmd()
	var outBuf bytes.Buffer
	root.SetOut(&outBuf)
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"du", rootDir, "--depth", "3", "--json"})
	if err := root.Execute(); err != nil {
		t.Fatalf("saber du on cyclic link tree failed: %v", err)
	}

	var rep DuReport
	if err := json.Unmarshal(outBuf.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal du json: %v", err)
	}
	if rep.TotalBytes != 5000 || rep.TotalFiles != 1 {
		t.Fatalf("cyclic link caused double count or skip failure: TotalBytes=%d TotalFiles=%d, want 5000 and 1",
			rep.TotalBytes, rep.TotalFiles)
	}
}
