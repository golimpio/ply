// Command plex-migrate moves a Plex library into ply: it adds Plex's library
// folders to ply, scans the media, joins the two by exact file path, matches
// titles by their TVDB/TMDB/IMDb ids, copies Plex's chosen artwork into ply's data
// folder (pinned over the provider's; nothing is written next to the media), and
// imports watch state. Plex is only ever read.
//
// Self-contained local mode (the default): give just the two data directories
// and run it on the machine that holds them — no running ply server needed.
//
//	plex-migrate \
//	  -plex-data "$HOME/Library/Application Support/Plex Media Server" \
//	  -ply-data  "$HOME/Library/Application Support/ply"
//
// It shows the plan and asks before applying it (-yes applies without asking).
// Add -dry-run to preview without writing anything. Add -ply-url/-ply-token to
// drive a running ply server over its API instead of the local database.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"ply/internal/probe"
	"ply/internal/store"
	"ply/tools/plex-migrate/migrate"
	"ply/tools/plex-migrate/plex"
)

type stringSlice []string

func (s *stringSlice) String() string     { return strings.Join(*s, ",") }
func (s *stringSlice) Set(v string) error { *s = append(*s, v); return nil }

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "plex-migrate:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		plexData  = flag.String("plex-data", "", "Plex data directory (DB mode: reads a copy of the database + bundles)")
		plexURL   = flag.String("plex-url", "", "Plex server URL (API mode), e.g. http://host:32400")
		plexToken = flag.String("plex-token", os.Getenv("PLEX_TOKEN"), "Plex X-Plex-Token (or env PLEX_TOKEN; never logged)")
		account   = flag.Int64("account", 1, "Plex account id whose watch state to read (DB mode)")
		plyData   = flag.String("ply-data", "", "ply data directory (its ply.db is configured, scanned and migrated)")
		plyURL    = flag.String("ply-url", "", "drive a running ply server over its API instead of the local database")
		plyToken  = flag.String("ply-token", os.Getenv("PLY_TOKEN"), "ply API token (or env PLY_TOKEN), with -ply-url")
		ffprobe   = flag.String("ffprobe", "ffprobe", "ffprobe binary for the local scan")
		dryRun    = flag.Bool("dry-run", false, "preview the plan without writing anything")
		yes       = flag.Bool("yes", false, "apply the plan without asking")
		noMatch   = flag.Bool("no-match", false, "do not match the titles (no TMDB/TVDB key needed); the rest migrates")
		audit     = flag.Bool("audit", false, "list what of Plex's ply does not have yet (read-only; ply may be running)")
		maps      stringSlice
	)
	flag.Var(&maps, "path-map", "rewrite Plex paths to ply paths, old=new (repeatable)")
	flag.Parse()

	if *plyData == "" {
		return fmt.Errorf("-ply-data is required (the ply data dir)")
	}
	// The local mode scans with ffprobe: check it before the Plex database is copied.
	if *plyURL == "" && !*dryRun && !*audit {
		if err := probe.CheckPrograms(context.Background(), probe.FFprobeProgram(*ffprobe)); err != nil {
			return err
		}
	}
	con := newConsole(os.Stdout, os.Stderr)
	defer con.finish() // before main prints an error
	var src plex.Source
	switch {
	case *plexData != "" && *plexURL != "":
		return fmt.Errorf("give either -plex-data (DB mode) or -plex-url (API mode), not both")
	case *plexData != "":
		con.Say("Reading the Plex database…")
		s, err := plex.OpenDB(context.Background(), *plexData, *account)
		if err != nil {
			return err
		}
		src = s
	case *plexURL != "":
		if *plexToken == "" {
			return fmt.Errorf("API mode needs -plex-token (or PLEX_TOKEN)")
		}
		src = plex.NewAPI(*plexURL, *plexToken)
	default:
		return fmt.Errorf("give -plex-data (DB mode) or -plex-url + -plex-token (API mode)")
	}
	defer src.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pm, err := migrate.ParsePathMap(maps)
	if err != nil {
		return err
	}
	j := &job{
		src: src, pm: pm, plyData: *plyData, ffprobe: *ffprobe, dryRun: *dryRun, yes: *yes, noMatch: *noMatch,
		con: con, in: os.Stdin,
		log: slog.New(slog.NewTextHandler(con.writer(os.Stderr), &slog.HandlerOptions{Level: slog.LevelWarn})),
	}
	switch {
	case *audit:
		return j.runAudit(ctx)
	case *plyURL != "":
		return j.runAPI(ctx, *plyURL, *plyToken)
	}
	return j.runLocal(ctx)
}

// runAudit lists what of Plex's ply does not have: it reads copies of both
// databases and changes nothing.
func (j *job) runAudit(ctx context.Context) error {
	j.con.Say("Auditing (read-only): what of Plex's ply does not have yet.")
	st, plyItems, done, err := migrate.OpenPlySnapshot(ctx, j.plyData)
	if err != nil {
		return err
	}
	defer done()
	plan, err := j.plan(ctx, plyItems, nil)
	if err != nil {
		return err
	}
	report, err := migrate.Audit(ctx, plan, st, j.src, j.progress())
	if err != nil {
		return err
	}
	j.con.Say(report.Render())
	j.con.Say("A run without -audit brings over what is missing, and leaves alone what is kept.")
	return nil
}

// job is one run of the tool, as the flags set it up.
type job struct {
	src     plex.Source
	pm      migrate.PathMap
	plyData string
	ffprobe string
	dryRun  bool
	yes     bool
	noMatch bool
	con     *console
	in      io.Reader // where the answer to the prompt comes from
	log     *slog.Logger
}

func (j *job) progress() migrate.Progress {
	return migrate.Progress{Say: j.con.Say, Step: j.con.Step}
}

// plan builds the migration plan against plyItems, with the matches skipped for
// -no-match: every mode (local, API, dry run, audit) plans the same way. With st
// (ply's store) the ops ply already has, or is to keep as it has them, are skipped
// too (migrate.SkipDone): a run again does only what is missing.
func (j *job) plan(ctx context.Context, plyItems []migrate.PlyItem, st *store.Store) (*migrate.Plan, error) {
	p, err := migrate.BuildPlan(ctx, j.src, plyItems, j.pm, j.progress())
	if err != nil {
		return nil, err
	}
	if j.noMatch {
		p.SkipMatches("-no-match")
	}
	if st != nil {
		err = migrate.SkipDone(ctx, p, st, j.src, j.progress())
	}
	return p, err
}

// runAPI drives a running ply server: it must already have scanned the media. It
// migrates matches and watch state; artwork needs the local mode.
func (j *job) runAPI(ctx context.Context, plyURL, plyToken string) error {
	st, plyItems, done, err := migrate.OpenPlySnapshot(ctx, j.plyData)
	if err != nil {
		return err
	}
	defer done()
	plan, err := j.plan(ctx, plyItems, st)
	if err != nil {
		return err
	}
	plan.SkipArt(migrate.ArtNeedsLocal)
	if j.dryRun {
		j.con.Say(plan.Render())
		j.con.Say("Dry run. Re-run without -dry-run to write.")
		return nil
	}
	return j.apply(ctx, plan, migrate.NewPlyClient(plyURL, plyToken), "Nothing migrated.")
}

// runLocal is self-contained: it adds Plex's library folders to ply, scans the
// media in process, then migrates matches, artwork and watch state.
func (j *job) runLocal(ctx context.Context) error {
	if j.dryRun {
		return j.previewLocal(ctx)
	}
	st, plyItems, err := migrate.SetupLocalLibrary(ctx, j.src, migrate.LocalOptions{
		DataDir: j.plyData, FFprobe: j.ffprobe, PathMap: j.pm, NoMatch: j.noMatch, Log: j.log, Prog: j.progress(),
	})
	if err != nil {
		return err
	}
	defer st.Close()

	plan, err := j.plan(ctx, plyItems, st)
	if err != nil {
		return err
	}
	target := migrate.NewLocalTarget(st, j.plyData, j.log)
	defer target.Close()
	return j.apply(ctx, plan, target,
		"Nothing migrated. The folders stay added and scanned in ply; run again to migrate.")
}

// apply shows the plan, asks before it changes anything (unless -yes), and
// applies it. declined is what it says when the answer is no.
func (j *job) apply(ctx context.Context, plan *migrate.Plan, target migrate.PlyTarget, declined string) error {
	j.con.Say(plan.Render())
	if !j.yes && !j.con.confirm(ctx, j.in, "Apply this migration?") {
		if err := ctx.Err(); err != nil {
			return err
		}
		j.con.Say(declined)
		return nil
	}
	j.con.Say("Migrating…")
	if err := migrate.Apply(ctx, plan, j.src, target, j.progress()); err != nil {
		return err
	}
	j.con.Say("Done. Start ply to browse the migrated library.")
	return nil
}

// previewLocal is the local mode's dry run: the folders it would add and the
// plan against what ply has indexed so far. Nothing is written.
func (j *job) previewLocal(ctx context.Context) error {
	libs, err := j.src.Libraries(ctx)
	if err != nil {
		return err
	}
	j.con.Say("Plex library folders that would be added to ply:")
	for _, lib := range libs {
		for _, p := range lib.Paths {
			j.con.Say(fmt.Sprintf("  [%s] %s", migrate.FolderKind(lib), j.pm.Map(p)))
		}
	}
	var (
		plyItems []migrate.PlyItem
		st       *store.Store
	)
	if _, err := os.Stat(filepath.Join(j.plyData, "ply.db")); err == nil {
		var done func()
		if st, plyItems, done, err = migrate.OpenPlySnapshot(ctx, j.plyData); err != nil {
			return err
		}
		defer done()
	}
	plan, err := j.plan(ctx, plyItems, st)
	if err != nil {
		return err
	}
	j.con.Say("")
	j.con.Say(plan.Render())
	j.con.Say("Dry run. Re-run without -dry-run to add the folders, scan and migrate.")
	return nil
}
