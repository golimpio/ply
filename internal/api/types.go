package api

import (
	"fmt"
	"path/filepath"
	"strconv"

	"ply/internal/playback"
	"ply/internal/probe"
	"ply/internal/store"
	"ply/internal/subs"
)

// Progress is the resume state of one file: where it stopped, and whether this file was watched.
type Progress struct {
	PositionSec float64 `json:"positionSec"`
	Watched     bool    `json:"watched"`
}

// WatchState says whether an item was watched (docs/DESIGN.md, "Watch state"). For an episode, or a
// film that no title is known for, it is its file's; for a film that has a title it is the film's:
// watched when any of its versions is, WatchedAt the latest time one was and PlayCount the highest
// count of any.
type WatchState struct {
	Watched   bool   `json:"watched"`
	WatchedAt *int64 `json:"watchedAt"` // unix seconds; null when not watched
	PlayCount int    `json:"playCount"` // times watched to the end or marked; 0 when not watched
}

// EpisodeCounts is how far through its episodes a show, a season or a series card is.
type EpisodeCounts struct {
	EpisodeCount    int `json:"episodeCount"`    // episodes in the library (one that has two files is one)
	WatchedEpisodes int `json:"watchedEpisodes"` // of them, watched
	InProgress      int `json:"inProgress"`      // of them, started and not watched
}

func episodeCounts(c store.EpisodeCounts) EpisodeCounts {
	return EpisodeCounts{EpisodeCount: c.EpisodeCount, WatchedEpisodes: c.Watched, InProgress: c.InProgress}
}

func watchState(p *store.Progress) WatchState {
	if p == nil || !p.Watched() {
		return WatchState{}
	}
	return WatchState{Watched: true, WatchedAt: &p.WatchedAt, PlayCount: p.PlayCount}
}

// ItemSummary is the list-view form of an item. addedAt is unix seconds; hdr
// is "hdr10", "hlg", "dv" or absent.
type ItemSummary struct {
	ID           int64     `json:"id"`
	Kind         string    `json:"kind"`
	Title        string    `json:"title"`
	Year         *int      `json:"year,omitempty"`
	Show         string    `json:"show,omitempty"`
	Season       *int      `json:"season,omitempty"`
	Episode      *int      `json:"episode,omitempty"`
	EpisodeTitle string    `json:"episodeTitle,omitempty"`
	DurationSec  float64   `json:"durationSec"`
	Container    string    `json:"container"`
	VideoCodec   string    `json:"videoCodec"`
	AudioCodec   string    `json:"audioCodec"`
	Width        int       `json:"width"`
	Height       int       `json:"height"`
	HDR          string    `json:"hdr,omitempty"`
	AddedAt      int64     `json:"addedAt"`
	Progress     *Progress `json:"progress"` // null when the file has not been started or watched
	Art          *ArtURLs  `json:"art"`      // null when there is no artwork
	WatchState

	// Metadata (M6): poster, backdrop and logo are image URLs, the frame-grab
	// Art above stays the fallback. Overview and Still are an episode's.
	MetaFields
	Overview string `json:"overview,omitempty"`
	Still    string `json:"still,omitempty"`
	// Ratings (M10) are an episode's own: its IMDb rating when it has one, [] when it has none.
	// A movie has no such field (its title's ratings are in Rating, and in meta.ratings).
	Ratings []RatingEntry `json:"ratings,omitzero"`
	// An extra's (M14): the name the player titles it with, and the type it is. Absent for
	// every other kind.
	ExtraName string `json:"extraName,omitempty"`
	ExtraType string `json:"extraType,omitempty"`
}

// Subtitle describes a selectable subtitle track. Key is the ffprobe stream
// index for an embedded track and ext<N> for a sidecar file. URL (WebVTT) is
// only set for text tracks; an Image track can only be burned into the video
// (POST /playback with subtitleIndex = the stream index).
type Subtitle struct {
	Key      string `json:"key"`
	Language string `json:"language"`
	Title    string `json:"title"`
	Format   string `json:"format"`
	Image    bool   `json:"image"`
	Forced   bool   `json:"forced"`
	Default  bool   `json:"default"`
	URL      string `json:"url,omitempty"`
	External bool   `json:"external,omitempty"`
	Path     string `json:"path,omitempty"`
}

// ItemDetail is the full item view.
type ItemDetail struct {
	ItemSummary
	Path      string         `json:"path"`   // base name only
	Folder    string         `json:"folder"` // the directory that holds the file
	Size      int64          `json:"size"`
	Bitrate   int64          `json:"bitrate"`
	Streams   []probe.Stream `json:"streams"`
	Subtitles []Subtitle     `json:"subtitles"`
	Playback  Playback       `json:"playback"`

	// Meta is the movie's title, or the show's for an episode; EpisodeInfo is the
	// episode's own metadata. Both are absent when there is none. (The spec calls
	// the second one "episode", which an item's episode number already is.)
	Meta        *TitleDetail `json:"meta,omitempty"`
	EpisodeInfo *EpisodeInfo `json:"episodeInfo,omitempty"`
}

// Playback is a delivery decision plus the URL to play.
type Playback struct {
	Method      string   `json:"method"`
	VideoAction string   `json:"videoAction"`
	AudioAction string   `json:"audioAction"`
	AudioIndex  int      `json:"audioIndex"`
	Reasons     []string `json:"reasons"`
	URL         string   `json:"url"` // empty until an HLS session is available (M3)
	SessionID   string   `json:"sessionId,omitempty"`
	StartSec    float64  `json:"startSec"`
}

// ShowSummary is one entry of GET /api/shows.
type ShowSummary struct {
	Show    string `json:"show"`
	Seasons []int  `json:"seasons"`
	EpisodeCounts
	// LatestAddedAt is the newest added_at of the show's episode files (unix seconds), for the
	// clients' "recently updated" order. Unlike the episode counts it includes the specials.
	LatestAddedAt int64 `json:"latestAddedAt"`

	Year     *int   `json:"year,omitempty"`
	Overview string `json:"overview,omitempty"`
	MetaFields
}

func summarize(e store.Entry) ItemSummary {
	s := ItemSummary{
		ID:          e.ID,
		Kind:        e.Kind,
		Title:       e.Title,
		DurationSec: e.DurationSec,
		Container:   e.Container,
		AddedAt:     e.AddedAt,
		MatchState:  e.MatchState, NeedsReview: e.NeedsReview,
	}
	if e.Year > 0 {
		s.Year = &e.Year
	}
	if e.Kind == store.KindEpisode {
		s.Show = e.Show
		s.Season = &e.Season
		s.Episode = &e.Episode
		s.EpisodeTitle = e.Title
		if s.Title == "" {
			s.Title = fmt.Sprintf("S%02dE%02d", e.Season, e.Episode)
		}
	}
	if e.Kind == store.KindExtra {
		s.ExtraName, s.ExtraType = e.ExtraName, e.ExtraType
	}
	if v, ok := playback.VideoStream(e.Streams); ok {
		s.VideoCodec, s.Width, s.Height, s.HDR = v.Codec, v.Width, v.Height, v.HDR()
	}
	if a, ok := playback.AudioStream(e.Streams, -1); ok {
		s.AudioCodec = a.Codec
	}
	s.Progress, s.WatchState = apiProgress(e.Progress), watchState(e.Progress)
	return s
}

// subtitlesOf lists the embedded subtitle streams, then the sidecar files.
func (s *Server) subtitlesOf(e store.Entry) []Subtitle {
	list := []Subtitle{}
	for _, st := range e.Streams {
		if st.Type != "subtitle" {
			continue
		}
		sub := Subtitle{
			Key:      strconv.Itoa(st.Index),
			Language: st.Language,
			Title:    st.Title,
			Format:   st.Codec,
			Image:    playback.IsImageSubtitle(st.Codec),
			Forced:   st.Forced,
			Default:  st.Default,
		}
		if s.Subs != nil && subs.IsText(st.Codec) {
			sub.URL = s.subtitleURL(e.ID, sub.Key)
		}
		list = append(list, sub)
	}
	for i, x := range e.External {
		sub := Subtitle{
			Key:      extKey(i),
			Language: x.Language,
			Format:   x.Format,
			Forced:   x.Forced,
			External: true,
			Path:     filepath.Base(x.Path),
		}
		if s.Subs != nil {
			sub.URL = s.subtitleURL(e.ID, sub.Key)
		}
		list = append(list, sub)
	}
	return list
}

func (s *Server) detail(e store.Entry, pb Playback) ItemDetail {
	streams := e.Streams
	if streams == nil {
		streams = []probe.Stream{}
	}
	return ItemDetail{
		ItemSummary: summarize(e),
		Path:        filepath.Base(e.Path),
		Folder:      filepath.Dir(e.Path),
		Size:        e.Size,
		Bitrate:     e.Bitrate,
		Streams:     streams,
		Subtitles:   s.subtitlesOf(e),
		Playback:    pb,
	}
}
