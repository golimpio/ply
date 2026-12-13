package main

import (
	"testing"

	"ply/internal/probe"
	"ply/internal/store"
	"ply/internal/subs"
)

// feederWithText is a feeder with a film whose container has a text track: the control
// that the kinds below are not wanted.
func feederWithText(t *testing.T) (*subsFeeder, store.Entry) {
	t.Helper()
	gen, err := subs.New(subs.Options{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	text := []probe.Stream{{Index: 0, Type: "video", Codec: "h264"}, {Index: 1, Type: "subtitle", Codec: "subrip", Language: "eng"}}
	return &subsFeeder{gen: gen, cancelled: map[int64]bool{}}, store.Entry{ID: 1, Kind: store.KindMovie, Path: "/m/a.mkv", Streams: text}
}

// A trailer's subtitles are not extracted ahead of time: it is played, not watched.
func TestSubsFeederSkipsTrailers(t *testing.T) {
	f, film := feederWithText(t)
	if !f.wants(film) {
		t.Fatal("control: a film with a text track is wanted")
	}
	tr := film
	tr.ID, tr.Kind, tr.Path = 2, store.KindTrailer, "/m/a-trailer.mkv"
	if f.wants(tr) {
		t.Error("a trailer is wanted for subtitle extraction")
	}
}

// An extra's subtitles are not extracted ahead of time either (docs/M14-EXTRAS.md):
// it is played, not watched.
func TestSubsFeederSkipsExtras(t *testing.T) {
	f, film := feederWithText(t)
	if !f.wants(film) {
		t.Fatal("control: a film with a text track is wanted")
	}
	ex := film
	ex.ID, ex.Kind, ex.Path = 2, store.KindExtra, "/m/a-featurette.mkv"
	if f.wants(ex) {
		t.Error("an extra is wanted for subtitle extraction")
	}
}
