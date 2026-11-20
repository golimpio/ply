//go:build unix

package probe

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCheckPrograms(t *testing.T) {
	dir := t.TempDir()
	script := func(name, body string, mode os.FileMode) string {
		t.Helper()
		bin := filepath.Join(dir, name)
		if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+body), mode); err != nil {
			t.Fatal(err)
		}
		return bin
	}
	// It answers -version and nothing else, so a check that forgets the flag fails.
	ok := script("ok", `[ "$1" = -version ] && echo 'ffmpeg version 9.0.2' && exit 0; exit 9`+"\n", 0o755)
	broken := script("broken", "echo 'dyld[42]: Library not loaded: @rpath/libvpx.8.dylib' >&2\nexit 134\n", 0o755)
	noExec := script("no-exec", "exit 0\n", 0o644)
	slow := script("slow", "exec /bin/sleep 30\n", 0o755) // PATH is emptied below
	missing := filepath.Join(dir, "missing")
	ctx := context.Background()

	if err := CheckPrograms(ctx, FFmpegProgram(ok), FFprobeProgram(ok)); err != nil {
		t.Fatalf("both run: %v", err)
	}

	// Not on PATH: the whole message, as a user reads it.
	t.Setenv("PATH", t.TempDir())
	err := CheckPrograms(ctx, FFmpegProgram(ok), FFprobeProgram(""))
	want := `ffprobe cannot be run: "ffprobe" is not on PATH` + "\n" + installFFmpeg + ", or give its path with -ffprobe <path>."
	if err == nil || err.Error() != want {
		t.Errorf("not on PATH:\n got %v\nwant %s", err, want)
	}

	for _, c := range []struct{ name, bin, want string }{
		{"missing", missing, missing + " does not exist"},
		{"not executable", noExec, noExec + " is not executable"},
		{"broken", broken, broken + " fails to start (exit status 134): dyld[42]: Library not loaded: @rpath/libvpx.8.dylib"},
	} {
		err := CheckPrograms(ctx, FFprobeProgram(c.bin))
		if err == nil || !strings.Contains(err.Error(), "ffprobe cannot be run: "+c.want+"\n") {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}

	// Two of them: one line each, and the shared install line once.
	err = CheckPrograms(ctx, FFmpegProgram(missing), FFprobeProgram(broken))
	if err == nil {
		t.Fatal("two broken: no error")
	}
	msg := err.Error()
	for _, s := range []string{"ffmpeg and ffprobe cannot be run:\n", "\n  ffmpeg: " + missing + " does not exist\n",
		"\n  ffprobe: " + broken + " fails to start", "or give their paths with -ffmpeg <path> -ffprobe <path>."} {
		if !strings.Contains(msg, s) {
			t.Errorf("two broken: %q not in\n%s", s, msg)
		}
	}
	if n := strings.Count(msg, installFFmpeg); n != 1 {
		t.Errorf("install line %d times, want once:\n%s", n, msg)
	}

	// One that hangs: it is given up on, and said so.
	old := checkTimeout
	checkTimeout = 200 * time.Millisecond
	t.Cleanup(func() { checkTimeout = old })
	start := time.Now()
	err = CheckPrograms(ctx, FFprobeProgram(slow))
	if err == nil || !strings.Contains(err.Error(), slow+" did not answer -version within 200ms") {
		t.Errorf("slow: err = %v", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("slow: took %v", d)
	}

	// A ctx that ends (Ctrl-C) is not blamed on the program.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if err := CheckPrograms(cctx, FFprobeProgram(ok)); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: err = %v, want context.Canceled", err)
	}
}
