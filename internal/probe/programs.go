package probe

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// Program is an external program ply runs, and how a user names another copy.
type Program struct {
	Name    string // "ffprobe"
	Bin     string // what is run: a name looked up on PATH, or a path
	Flag    string // the flag that names it: "-ffprobe"
	Install string // where it comes from
}

const installFFmpeg = "Install FFmpeg (https://ffmpeg.org/download.html; for a Mac, a static build from https://evermeet.cx/ffmpeg/)"

// FFmpegProgram is ffmpeg as bin names it ("" is "ffmpeg" on PATH).
func FFmpegProgram(bin string) Program {
	return Program{Name: "ffmpeg", Bin: orName(bin, "ffmpeg"), Flag: "-ffmpeg", Install: installFFmpeg}
}

// FFprobeProgram is ffprobe as bin names it ("" is "ffprobe" on PATH).
func FFprobeProgram(bin string) Program {
	return Program{Name: "ffprobe", Bin: orName(bin, "ffprobe"), Flag: "-ffprobe", Install: installFFmpeg}
}

func orName(bin, name string) string {
	if bin == "" {
		return name
	}
	return bin
}

// checkTimeout bounds each "-version"; a test shortens it.
var checkTimeout = 10 * time.Second

// CheckPrograms runs "<bin> -version" for each program, so that one that is
// missing or does not start (a shared library it links is gone) is reported once,
// before any work, instead of once for every file or play. It returns nil if all
// of them run; otherwise its error says why for each one that does not, and how
// to fix it:
//
//	ffprobe cannot be run: "ffprobe" is not on PATH
//	Install FFmpeg (...), or give its path with -ffprobe <path>.
//
// A ctx that ends first returns ctx's error.
func CheckPrograms(ctx context.Context, progs ...Program) error {
	var bad []Program
	var why []string
	for _, p := range progs {
		w := problem(ctx, p.Bin)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if w != "" {
			bad, why = append(bad, p), append(why, w)
		}
	}
	if len(bad) == 0 {
		return nil
	}
	var b strings.Builder
	if len(bad) == 1 {
		fmt.Fprintf(&b, "%s cannot be run: %s\n", bad[0].Name, why[0])
	} else {
		names := make([]string, len(bad))
		for i, p := range bad {
			names[i] = p.Name
		}
		fmt.Fprintf(&b, "%s cannot be run:\n", strings.Join(names, " and "))
		for i, p := range bad {
			fmt.Fprintf(&b, "  %s: %s\n", p.Name, why[i])
		}
	}
	var installs, flags []string
	for _, p := range bad {
		if !slices.Contains(installs, p.Install) {
			installs = append(installs, p.Install)
		}
		flags = append(flags, p.Flag+" <path>")
	}
	its := "its path"
	if len(bad) > 1 {
		its = "their paths"
	}
	fmt.Fprintf(&b, "%s, or give %s with %s.", strings.Join(installs, "; "), its, strings.Join(flags, " "))
	return errors.New(b.String())
}

// problem says why bin does not run, or "" if it does.
func problem(ctx context.Context, bin string) string {
	path, err := exec.LookPath(bin)
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return fmt.Sprintf("%q is not on PATH", bin)
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Sprintf("%s does not exist", bin)
	case errors.Is(err, fs.ErrPermission):
		return fmt.Sprintf("%s is not executable", bin)
	case err != nil:
		return err.Error()
	}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "-version")
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.CombinedOutput()
	switch {
	case err == nil:
		return ""
	case ctx.Err() != nil:
		return fmt.Sprintf("%s did not answer -version within %s", path, checkTimeout)
	}
	if line := firstLine(string(out)); line != "" {
		return fmt.Sprintf("%s fails to start (%v): %s", path, err, line)
	}
	return fmt.Sprintf("%s fails to start (%v)", path, err)
}
