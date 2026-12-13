package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"ply/internal/probe"
)

func TestMoveItemKeepsIdAndWhatHangsOffIt(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "ply.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	streams := []probe.Stream{{Index: 0, Type: "video", Codec: "h264"}}
	id, err := s.UpsertItem(ctx, &Item{Kind: "movie", Title: "movie", Path: "/m/movie.mkv", Root: "/m",
		Size: 10, MTime: 20, Container: "mkv", DurationSec: 600}, streams)
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.UpsertItem(ctx, &Item{Kind: "movie", Title: "other", Path: "/m/other.mkv", Root: "/m",
		Size: 11, MTime: 21}, streams)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetProgress(ctx, id, 30, 600); err != nil {
		t.Fatal(err)
	}

	to := &Item{Kind: "episode", Title: "Pilot", Year: 0, Show: "Show", Season: 1, Episode: 2,
		Path: "/n/Show/S01E02.mkv", Root: "/n", MTime: 25}
	if err := s.MoveItem(ctx, id, to); err != nil {
		t.Fatal(err)
	}
	e, err := s.GetEntry(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if e.Path != to.Path || e.Root != to.Root || e.Kind != "episode" || e.Show != "Show" || e.Season != 1 ||
		e.Episode != 2 || e.Title != "Pilot" {
		t.Errorf("moved item = %+v, want the new path and its parsed fields", e.Item)
	}
	if e.MTime != 25 {
		t.Errorf("mtime = %d, want the moved file's (25)", e.MTime)
	}
	if e.Size != 10 || e.Container != "mkv" || e.DurationSec != 600 {
		t.Errorf("moved item = %+v, want size and probe data kept", e.Item)
	}
	if len(e.Streams) != 1 || e.Progress == nil || e.Progress.PositionSec != 30 {
		t.Errorf("streams %v, progress %+v: want both kept", e.Streams, e.Progress)
	}
	if o, err := s.GetEntry(ctx, other); err != nil || o.Path != "/m/other.mkv" {
		t.Errorf("another item changed: %+v, %v", o.Item, err)
	}

	if err := s.MoveItem(ctx, id+100, to); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown id: %v, want ErrNotFound", err)
	}
	if err := s.MoveItem(ctx, other, to); err == nil {
		t.Error("moving onto a path that is taken succeeded")
	}
}

// A move writes what the new path says about an aside too: a renamed extra takes its new
// name, and one moved into another film's folder belongs to that film (its old owner no
// longer lists it). A trailer's owner_dir follows it the same way.
func TestMoveItemWritesAsideFields(t *testing.T) {
	s, _ := openTemp(t)
	ctx := context.Background()
	_, heat := linkedMovie(t, s, "/m/Heat (1995)/Heat (1995).mkv", "Heat", 1995, 949)
	_, alien := linkedMovie(t, s, "/m/Alien (1979)/Alien (1979).mkv", "Alien", 1979, 348)
	ex := addExtra(t, s, &Item{Kind: KindExtra, Title: "Heat", Year: 1995, OwnerDir: "/m/Heat (1995)",
		ExtraType: ExtraFeaturette, ExtraName: "x", Path: "/m/Heat (1995)/Featurettes/x.mkv",
		Root: "/m", Size: 10, MTime: 5, Container: "mkv", DurationSec: 120})
	tr := addTrailer(t, s, trailerAt("/m/Heat (1995)/Heat (1995)-trailer.mp4", "/m/Heat (1995)", "Heat", 1995, ""))
	if got := extraIDs(t, s, heat); len(got) != 1 || got[0] != ex {
		t.Fatalf("control: Heat's extras = %v, want [%d]", got, ex)
	}
	if got := trailerIDs(t, s, heat); len(got) != 1 || got[0] != tr {
		t.Fatalf("control: Heat's trailers = %v, want [%d]", got, tr)
	}

	// Renamed in its folder: the extra takes the new name and keeps its type.
	renamed := &Item{Kind: KindExtra, Title: "Heat", Year: 1995, OwnerDir: "/m/Heat (1995)",
		ExtraType: ExtraFeaturette, ExtraName: "Making of", Path: "/m/Heat (1995)/Featurettes/Making of.mkv",
		Root: "/m", Size: 10, MTime: 6}
	if err := s.MoveItem(ctx, ex, renamed); err != nil {
		t.Fatal(err)
	}
	if e, err := s.GetEntry(ctx, ex); err != nil || e.Item.ExtraName != "Making of" || e.Item.ExtraType != ExtraFeaturette {
		t.Fatalf("after the rename: %+v, %v; want the extra \"Making of\"", e.Item, err)
	}

	// Moved into another film's folder: that title lists it, and Heat does not.
	moved := *renamed
	moved.Path = "/m/Alien (1979)/Featurettes/Making of.mkv"
	moved.OwnerDir, moved.Title, moved.Year = "/m/Alien (1979)", "Alien", 1979
	if err := s.MoveItem(ctx, ex, &moved); err != nil {
		t.Fatal(err)
	}
	if got := extraIDs(t, s, alien); len(got) != 1 || got[0] != ex {
		t.Errorf("Alien's extras = %v, want [%d]", got, ex)
	}
	if got := extraIDs(t, s, heat); len(got) != 0 {
		t.Errorf("Heat's extras = %v, want none (moved away)", got)
	}

	// A trailer moved to another film's folder follows its owner too.
	trMoved := &Item{Kind: KindTrailer, Title: "Alien", Year: 1979, OwnerDir: "/m/Alien (1979)",
		Path: "/m/Alien (1979)/Alien (1979)-trailer.mp4", Root: "/m", Size: 10, MTime: 7}
	if err := s.MoveItem(ctx, tr, trMoved); err != nil {
		t.Fatal(err)
	}
	if got := trailerIDs(t, s, alien); len(got) != 1 || got[0] != tr {
		t.Errorf("Alien's trailers = %v, want [%d]", got, tr)
	}
	if got := trailerIDs(t, s, heat); len(got) != 0 {
		t.Errorf("Heat's trailers = %v, want none (moved away)", got)
	}

	// A file that becomes an extra takes its owner and extra fields too (the move changes
	// its kind, the other branch of MoveItem).
	loose, looseTitle := linkedMovie(t, s, "/m/Loose (2000)/Loose (2000).mkv", "Loose", 2000, 100)
	if _, err := s.GetEntry(ctx, loose); err != nil {
		t.Fatalf("control: the loose film is there: %v", err)
	}
	asExtra := &Item{Kind: KindExtra, Title: "Heat", Year: 1995, OwnerDir: "/m/Heat (1995)",
		ExtraType: ExtraFeaturette, ExtraName: "Loose Making",
		Path: "/m/Heat (1995)/Featurettes/Loose Making.mkv", Root: "/m", Size: 10, MTime: 8}
	if err := s.MoveItem(ctx, loose, asExtra); err != nil {
		t.Fatal(err)
	}
	if e, err := s.GetEntry(ctx, loose); err != nil || e.Item.Kind != KindExtra ||
		e.Item.OwnerDir != "/m/Heat (1995)" || e.Item.ExtraType != ExtraFeaturette || e.Item.ExtraName != "Loose Making" {
		t.Errorf("a film moved into an extras folder: %+v, %v; want the extra's owner and fields", e.Item, err)
	}
	if got := extraIDs(t, s, heat); len(got) != 1 || got[0] != loose {
		t.Errorf("Heat's extras = %v, want only the film that became one ([%d])", got, loose)
	}
	if files, err := s.TitleFiles(ctx, looseTitle); err != nil || len(files) != 0 {
		t.Errorf("the title the film left has files %+v, %v; want none", files, err)
	}
}

func TestFingerprints(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "ply.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var ids []int64
	for i, fp := range []string{"", "abc", "", ""} {
		id, err := s.UpsertItem(ctx, &Item{Kind: "movie", Path: filepath.Join("/m", string(rune('a'+i))+".mkv"),
			Root: "/m", Size: 10, MTime: 20, Fingerprint: fp}, nil)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}

	if got, err := s.PathsWithFingerprint(ctx, 10, "abc"); err != nil || len(got) != 1 || got[0] != "/m/b.mkv" {
		t.Errorf("PathsWithFingerprint(10, abc) = %v, %v", got, err)
	}
	if got, _ := s.PathsWithFingerprint(ctx, 11, "abc"); len(got) != 0 {
		t.Errorf("another size matched: %v", got)
	}

	// The cursor pages through the items without one.
	page, err := s.WithoutFingerprint(ctx, 0, 2)
	if err != nil || len(page) != 2 || page[0].ID != ids[0] || page[1].ID != ids[2] {
		t.Fatalf("first page = %+v, %v; want items 1 and 3", page, err)
	}
	if page, _ := s.WithoutFingerprint(ctx, page[1].ID, 2); len(page) != 1 || page[0].ID != ids[3] {
		t.Errorf("second page = %+v, want item 4", page)
	}

	// A fingerprint read from a file that has changed since is not recorded.
	if err := s.SetFingerprint(ctx, ids[0], 10, 21, "stale"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetFingerprint(ctx, ids[0], 11, 20, "stale"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.PathsWithFingerprint(ctx, 10, "stale"); len(got) != 0 {
		t.Errorf("a stale fingerprint was recorded: %v", got)
	}
	if err := s.SetFingerprint(ctx, ids[0], 10, 20, "fresh"); err != nil { // control
		t.Fatal(err)
	}
	if got, _ := s.PathsWithFingerprint(ctx, 10, "fresh"); len(got) != 1 {
		t.Errorf("control: the fingerprint was not recorded: %v", got)
	}
}
