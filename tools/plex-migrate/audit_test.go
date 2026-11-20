package main

import (
	"context"
	"path/filepath"
	"testing"

	"ply/internal/store"
	"ply/tools/plex-migrate/migrate"
	"ply/tools/plex-migrate/plex"
)

// oneFilm is a Plex library of one film, watched.
type oneFilm struct{ path string }

func (o oneFilm) Libraries(context.Context) ([]plex.Library, error) {
	return []plex.Library{{Kind: plex.Movie, Paths: []string{filepath.Dir(o.path)}}}, nil
}
func (o oneFilm) Items(context.Context) ([]plex.Item, error) {
	return []plex.Item{{RatingKey: "1", Kind: plex.Movie, Title: "Heat", Year: 1995, IDs: plex.IDs{TMDB: 949},
		Files: []string{o.path}, Watch: plex.Watch{ViewCount: 1}}}, nil
}
func (o oneFilm) Art(context.Context, plex.Item, string) ([]byte, error) { return nil, plex.ErrNoArt }
func (o oneFilm) Close() error                                           { return nil }

// Every mode plans through job.plan, so -no-match skips the matches in each of them
// (local, API, dry run, audit); without it they are planned.
func TestJobPlanNoMatch(t *testing.T) {
	film := filepath.Join(t.TempDir(), "Heat (1995).mkv")
	plyItems := []migrate.PlyItem{{ID: 1, Kind: "movie", Path: film}}
	for _, noMatch := range []bool{false, true} {
		c, _, _ := testConsole(false)
		j := &job{src: oneFilm{film}, con: c, noMatch: noMatch}
		p, err := j.plan(context.Background(), plyItems, nil)
		if err != nil {
			t.Fatal(err)
		}
		matches := 0
		for _, op := range p.Ops {
			if op.Type == migrate.OpMatchMovie {
				matches++
				if op.Skip != noMatch {
					t.Errorf("-no-match=%v: the match is skipped = %v", noMatch, op.Skip)
				}
			}
		}
		if matches != 1 {
			t.Errorf("-no-match=%v: %d match ops, want 1", noMatch, matches)
		}
	}
}

// Given ply's store, job.plan skips what ply already has: a run again does only
// what is missing. Without it (the audit's plan) nothing is skipped as done.
func TestJobPlanSkipsDone(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	film := filepath.Join(dir, "Heat (1995).mkv")
	st, err := store.Open(filepath.Join(dir, "ply.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	id, err := st.UpsertItem(ctx, &store.Item{Kind: store.KindMovie, Title: "Heat", Year: 1995, Path: film,
		Root: dir, Size: 1, MTime: 1, Container: "mkv", DurationSec: 100}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetItemWatched(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	plyItems := []migrate.PlyItem{{ID: id, Kind: "movie", Path: film}}
	watched := func(p *migrate.Plan) migrate.Op {
		for _, op := range p.Ops {
			if op.Type == migrate.OpWatched {
				return op
			}
		}
		t.Fatal("no watched op")
		return migrate.Op{}
	}
	c, _, _ := testConsole(false)
	j := &job{src: oneFilm{film}, con: c}
	p, err := j.plan(ctx, plyItems, nil)
	if err != nil {
		t.Fatal(err)
	}
	if op := watched(p); op.Skip { // the control
		t.Fatalf("without the store: %+v, want it planned", op)
	}
	if p, err = j.plan(ctx, plyItems, st); err != nil {
		t.Fatal(err)
	}
	if op := watched(p); !op.Skip || op.Reason != "already in ply" {
		t.Errorf("with the store: %+v, want it skipped as already in ply", op)
	}
}
