package migrate

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"ply/internal/config"
	"ply/internal/metadata"
	"ply/tools/plex-migrate/plex"
)

// keysWhere is where the keys are set.
const keysWhere = "ply's Settings (or " + config.TMDBKeyEnv + ", " + config.TVDBKeyEnv + " and " + config.TVDBPINEnv + ")"

// noMatchHint ends what CheckKeys says: the way to go on without matching.
const noMatchHint = "or pass -no-match to migrate the rest without matching the titles. " +
	"No folder was added and nothing was migrated."

// CheckKeys tests, before anything is done, the keys the matching of Plex's items
// needs, the way the Test button of ply's settings page does. Films are matched at
// TMDB. A show tries its ids in order (matchRefs: TVDB, TMDB, IMDb) and goes on
// past one whose provider has no key, so it is matched at the provider of its
// first id that has one; a show none of whose ids has a key (one from Plex's old
// TheTVDB agent has only its TVDB id) needs the key of its first. Each provider is
// tested once. A key that is missing or refused, a provider out of reach, or
// lookups switched off is an error that says which, for how many titles, why and
// how to fix it: otherwise every match would fail, or be skipped, the same way.
func CheckKeys(ctx context.Context, s *metadata.Settings, items []plex.Item) error {
	r := s.Resolve(ctx)
	has := map[string]bool{metadata.SourceTMDB: r.KeySet(), metadata.SourceTVDB: r.TVDBKeySet()}
	needs := map[string]*keyNeed{}
	var order []string // the providers needed, in the order first needed
	add := func(provider string) *keyNeed {
		if needs[provider] == nil {
			needs[provider] = &keyNeed{}
			order = append(order, provider)
		}
		return needs[provider]
	}
	for _, it := range items {
		switch refs := matchRefs(it.IDs, it.Kind == plex.Show); {
		case len(refs) == 0:
		case it.Kind == plex.Movie:
			add(metadata.SourceTMDB).films++
		case it.Kind == plex.Show:
			add(showProvider(refs, has)).shows++
		}
	}
	if len(order) == 0 {
		return nil
	}
	if !r.Enabled {
		return errors.New("titles cannot be matched: online lookups are off in ply's Settings.\n" +
			"Turn them on there, " + noMatchHint)
	}
	var problems []string
	for _, provider := range order {
		err := s.Test(ctx, provider)
		if ctx.Err() != nil {
			return ctx.Err() // Ctrl-C: not a problem with the key
		}
		if err != nil {
			problems = append(problems, fmt.Sprintf("  %s (%s): %s", strings.ToUpper(provider), needs[provider], keyProblem(err)))
		}
	}
	if len(problems) == 0 {
		return nil
	}
	return fmt.Errorf("titles cannot be matched:\n%s\nSet the keys in %s, %s", strings.Join(problems, "\n"), keysWhere, noMatchHint)
}

// keyNeed is how many titles a provider's key is needed for.
type keyNeed struct{ films, shows int }

func (n keyNeed) String() string {
	var parts []string
	if n.films > 0 {
		parts = append(parts, plural(n.films, "film"))
	}
	if n.shows > 0 {
		parts = append(parts, plural(n.shows, "show"))
	}
	return strings.Join(parts, ", ")
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// showProvider is the provider a show's match goes to with the keys has says are
// set: that of its first ref whose provider has a key (an IMDb id is looked up at
// TVDB first, then TMDB), else that of its first ref.
func showProvider(refs []metadata.Ref, has map[string]bool) string {
	first := ""
	for _, ref := range refs {
		var options []string
		switch {
		case ref.TMDBID > 0:
			options = []string{metadata.SourceTMDB}
		case ref.TVDBID > 0:
			options = []string{metadata.SourceTVDB}
		default: // IMDb
			options = []string{metadata.SourceTVDB, metadata.SourceTMDB}
		}
		if first == "" {
			first = options[0]
		}
		for _, p := range options {
			if has[p] {
				return p
			}
		}
	}
	return first
}

// keyProblem says why a key test failed. The errors never hold a key or a PIN.
func keyProblem(err error) string {
	if errors.Is(err, metadata.ErrNoTMDB) || errors.Is(err, metadata.ErrNoTVDB) {
		return "no key"
	}
	return err.Error()
}
