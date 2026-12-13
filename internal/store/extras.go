package store

import "context"

// The types of extra (docs/M14-EXTRAS.md, "Types"): Plex's names, which is also the order
// the clients show their groups in.
const (
	ExtraFeaturette      = "featurette"
	ExtraBehindTheScenes = "behindthescenes"
	ExtraDeleted         = "deleted"
	ExtraInterview       = "interview"
	ExtraScene           = "scene"
	ExtraShort           = "short"
	ExtraOther           = "other"
)

// ExtraTypes is every type of extra, in display order: the first group of a title's page
// is the first here.
var ExtraTypes = []string{
	ExtraFeaturette, ExtraBehindTheScenes, ExtraDeleted, ExtraInterview, ExtraScene, ExtraShort, ExtraOther,
}

// Listed reports whether a kind is one the library lists: a film or an episode. A trailer
// and an extra are played, never listed.
func Listed(kind string) bool { return kind == KindMovie || kind == KindEpisode }

// listedSQL is Listed as SQL, for a kind column: every query that used to exclude
// trailers excludes extras with it, so there is no second list of the kinds.
func listedSQL(col string) string { return col + " IN ('movie', 'episode')" }

// TitleExtras returns the extras of a title, ordered by path: by the same owner rules as
// its trailers (ownedItems), which is all an extra has of a title. The API orders them for
// display.
func (s *Store) TitleExtras(ctx context.Context, titleID int64) ([]Item, error) {
	return s.ownedItems(ctx, KindExtra, titleID)
}
