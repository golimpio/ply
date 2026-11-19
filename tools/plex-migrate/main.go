// Command plex-migrate moves a Plex library into ply: it adds Plex's library
// folders to ply, scans the media, joins the two by exact file path, writes
// Plex's chosen artwork as sidecars (which ply serves over TMDB and pins),
// imports watch state, and matches titles by their IMDb/TMDB ids. Plex is only
// ever read.
//
// Self-contained local mode (the default): give just the two data directories
// and run it on the machine that holds them — no running ply server needed.
//
//	plex-migrate \
//	  -plex-data "$HOME/Library/Application Support/Plex Media Server" \
//	  -ply-data  "$HOME/Library/Application Support/ply"
//
// Add -dry-run to preview the plan without writing. Add -ply-url/-ply-token to
// drive a running ply server over its API instead of the local database.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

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
		force     = flag.Bool("force", false, "overwrite existing sidecars")
		maps      stringSlice
	)
	flag.Var(&maps, "path-map", "rewrite Plex paths to ply paths, old=new (repeatable)")
	flag.Parse()

	if *plyData == "" {
		return fmt.Errorf("-ply-data is required (the ply data dir)")
	}
	var src plex.Source
	switch {
	case *plexData != "" && *plexURL != "":
		return fmt.Errorf("give either -plex-data (DB mode) or -plex-url (API mode), not both")
	case *plexData != "":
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
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))

	pm, err := migrate.ParsePathMap(maps)
	if err != nil {
		return err
	}

	if *plyURL != "" {
		return runAPI(ctx, src, pm, *plyData, *plyURL, *plyToken, *dryRun, *force)
	}
	return runLocal(ctx, src, pm, *plyData, *ffprobe, *dryRun, *force, log)
}

// runAPI drives a running ply server: it must already have scanned the media.
func runAPI(ctx context.Context, src plex.Source, pm migrate.PathMap, plyData, plyURL, plyToken string, dryRun, force bool) error {
	plyItems, err := migrate.ReadPlyItems(ctx, plyData)
	if err != nil {
		return err
	}
	plan, err := migrate.BuildPlan(ctx, src, plyItems, pm, force)
	if err != nil {
		return err
	}
	fmt.Print(plan.Render())
	if dryRun {
		fmt.Println("\nDry run. Re-run without -dry-run to write.")
		return nil
	}
	fmt.Println("\nApplying…")
	client := migrate.NewPlyClient(plyURL, plyToken)
	if err := migrate.Apply(ctx, plan, src, client, force, func(s string) { fmt.Println(s) }); err != nil {
		return err
	}
	fmt.Println("Done.")
	return nil
}

// runLocal is self-contained: it adds Plex's library folders to ply, scans the
// media in process, then migrates artwork, watch state and matches.
func runLocal(ctx context.Context, src plex.Source, pm migrate.PathMap, plyData, ffprobe string, dryRun, force bool, log *slog.Logger) error {
	if dryRun {
		libs, err := src.Libraries(ctx)
		if err != nil {
			return err
		}
		fmt.Println("Plex library folders that would be added to ply:")
		for _, lib := range libs {
			kind := "movies"
			if lib.Kind == plex.Show {
				kind = "shows"
			}
			for _, p := range lib.Paths {
				fmt.Printf("  [%s] %s\n", kind, pm.Map(p))
			}
		}
		var plyItems []migrate.PlyItem
		if _, err := os.Stat(filepath.Join(plyData, "ply.db")); err == nil {
			if plyItems, err = migrate.ReadPlyItems(ctx, plyData); err != nil {
				return err
			}
		}
		plan, err := migrate.BuildPlan(ctx, src, plyItems, pm, force)
		if err != nil {
			return err
		}
		fmt.Println()
		fmt.Print(plan.Render())
		fmt.Println("\nDry run. Re-run without -dry-run to add the folders, scan and migrate.")
		return nil
	}

	fmt.Println("Adding Plex library folders to ply and scanning the media (this can take a while)…")
	st, plyItems, err := migrate.SetupLocalLibrary(ctx, plyData, src, pm, ffprobe, log)
	if err != nil {
		return err
	}
	defer st.Close()

	plan, err := migrate.BuildPlan(ctx, src, plyItems, pm, force)
	if err != nil {
		return err
	}
	fmt.Print(plan.Render())
	fmt.Println("\nApplying…")
	target := migrate.NewLocalTarget(st, log)
	defer target.Close()
	if err := migrate.Apply(ctx, plan, src, target, force, func(s string) { fmt.Println(s) }); err != nil {
		return err
	}
	fmt.Println("Done. Start ply to browse the migrated library.")
	return nil
}
