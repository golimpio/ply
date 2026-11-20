//go:build unix

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Without a working ffmpeg and ffprobe ply does not start: it says which one,
// why and how to fix it, and makes nothing, neither the data nor the log
// directory. With both it gets past the check (here to a port it cannot listen on).
func TestRunNeedsFFmpegAndFFprobe(t *testing.T) {
	home := isolateRun(t)
	oldArgs := os.Args
	t.Cleanup(func() { os.Args = oldArgs })
	start := func(ffmpeg, ffprobe string) (data string, err error) {
		t.Helper()
		data = filepath.Join(t.TempDir(), "data")
		os.Args = []string{"ply", "-data", data, "-addr", "127.0.0.1:99999", "-hwaccel", "none", "-ffmpeg", ffmpeg}
		if ffprobe != "" {
			os.Args = append(os.Args, "-ffprobe", ffprobe)
		}
		return data, run(false)
	}
	logDir := filepath.Join(home, "log")

	missing := filepath.Join(t.TempDir(), "ffmpeg")
	broken := filepath.Join(t.TempDir(), "ffprobe")
	if err := os.WriteFile(broken, []byte("#!/bin/sh\necho 'dyld[1]: Library not loaded: libvpx.8.dylib' >&2\nexit 134\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := start(missing, broken)
	if err == nil {
		t.Fatal("ply started without ffmpeg and ffprobe")
	}
	for _, s := range []string{"ffmpeg and ffprobe cannot be run:", missing + " does not exist", "libvpx.8.dylib", "-ffmpeg <path> -ffprobe <path>"} {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("%q not in the error:\n%v", s, err)
		}
	}
	for _, dir := range []string{data, logDir} {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("ply made %s although it cannot run ffmpeg: %v", dir, err)
		}
	}

	// Positive control: with both answering -version, ply makes its directories
	// and stops later, at the listen. ffprobe is the one beside -ffmpeg, as in
	// a static build or jellyfin-ffmpeg, on no PATH.
	bin := t.TempDir()
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\necho 'version 9.0.2'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", t.TempDir())
	data, err = start(filepath.Join(bin, "ffmpeg"), "")
	if err == nil || strings.Contains(err.Error(), "cannot be run") {
		t.Fatalf("working ffmpeg and ffprobe: err = %v, want the listen error", err)
	}
	for _, dir := range []string{data, logDir} {
		if _, err := os.Stat(dir); err != nil {
			t.Errorf("working ffmpeg and ffprobe: %s not made: %v", dir, err)
		}
	}
}
