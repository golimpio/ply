package stream

import (
	"os"
	"path/filepath"
	"strings"
)

// jellyfinFFmpeg are the places jellyfin-ffmpeg (a build with the hardware
// acceleration and filters Plex-like servers need) is usually installed.
var jellyfinFFmpeg = []string{
	"/usr/lib/jellyfin-ffmpeg/ffmpeg",
	"/opt/homebrew/opt/jellyfin-ffmpeg/bin/ffmpeg",
	"/usr/local/opt/jellyfin-ffmpeg/bin/ffmpeg",
}

// ResolveFFmpeg picks the ffmpeg binary. An explicit choice (anything but
// the default name) is used as given; otherwise jellyfin-ffmpeg if installed,
// else "ffmpeg" from PATH.
func ResolveFFmpeg(configured string) string {
	return resolveFFmpeg(configured, jellyfinFFmpeg)
}

func resolveFFmpeg(configured string, candidates []string) string {
	if configured != "" && configured != "ffmpeg" {
		return configured
	}
	for _, c := range candidates {
		if isExecutable(c) {
			return c
		}
	}
	return "ffmpeg"
}

// ResolveFFprobe picks the ffprobe binary to go with ffmpeg (ResolveFFmpeg's
// pick). An explicit choice is used as given; otherwise, when ffmpeg is a path,
// the ffprobe next to it if there is one (FFmpeg's builds ship the two together,
// and jellyfin-ffmpeg puts neither on PATH), else "ffprobe" from PATH.
func ResolveFFprobe(configured, ffmpeg string) string {
	if configured != "" && configured != "ffprobe" {
		return configured
	}
	if strings.ContainsRune(ffmpeg, filepath.Separator) || strings.ContainsRune(ffmpeg, '/') {
		next := filepath.Join(filepath.Dir(ffmpeg), "ffprobe"+filepath.Ext(ffmpeg)) // ffprobe.exe beside ffmpeg.exe
		if isExecutable(next) {
			return next
		}
	}
	return "ffprobe"
}

func isExecutable(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0
}
