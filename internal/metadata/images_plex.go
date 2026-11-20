package metadata

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"ply/internal/store"
)

// Images imported from a Plex library (tools/plex-migrate) are held by ply itself,
// under <data>/images/plex/<sha256>.<ext>, named by their content, and referred to
// as "plex:/<sha256>.<ext>". Nothing is fetched for them; they are pinned in their
// slot like any artwork, and Prune drops the ones nothing uses any more.

const (
	plexDir       = "plex"
	plexRefPrefix = store.PlexImagePrefix
	// plexPruneGrace: Prune leaves an imported image this young alone, so a migration
	// writing next to a running ply cannot lose one between its import and its pin.
	plexPruneGrace = time.Hour
)

var plexImageFile = regexp.MustCompile(`^[0-9a-f]{64}\.(jpg|png|webp)$`)

// PlexImageTypes are the content types of the imported images, by extension.
var PlexImageTypes = map[string]string{".jpg": "image/jpeg", ".png": "image/png", ".webp": "image/webp"}

// ValidPlexImage reports whether file is the name of an imported image.
func ValidPlexImage(file string) bool { return plexImageFile.MatchString(file) }

// PlexFile returns the file name of a "plex:/<sha256>.jpg" image ref; ok is false
// for any other ref or a name that may not be served.
func PlexFile(ref string) (file string, ok bool) {
	rest, found := strings.CutPrefix(ref, plexRefPrefix)
	if !found || !ValidPlexImage(rest) {
		return "", false
	}
	return rest, true
}

// ImportPlexImage stores the image b under imagesDir (<data>/images) and returns
// its ref. b must be a JPEG, PNG or WebP picture of at most MaxImageBytes; anything
// else is ErrBadImage. Importing the same picture again writes nothing.
func ImportPlexImage(imagesDir string, b []byte) (string, error) {
	if len(b) > MaxImageBytes {
		return "", fmt.Errorf("%w: %d bytes is over the limit", ErrBadImage, len(b))
	}
	ext := ""
	for e := range PlexImageTypes {
		if looksLike(e, b) {
			ext = e
			break
		}
	}
	if ext == "" {
		return "", fmt.Errorf("%w: not a JPEG, PNG or WebP picture", ErrBadImage)
	}
	sum := sha256.Sum256(b)
	file := hex.EncodeToString(sum[:]) + ext
	dest := filepath.Join(imagesDir, plexDir, file)
	if _, err := os.Stat(dest); err == nil {
		// The name is the content: it is there already. It is made young again, so that
		// Prune (plexPruneGrace) does not drop it before the caller pins it.
		now := time.Now()
		if err := os.Chtimes(dest, now, now); err != nil {
			return "", err
		}
		return plexRefPrefix + file, nil
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", err
	}
	// ".dl-": Prune leaves a file being written alone.
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".dl-*")
	if err != nil {
		return "", err
	}
	_, err = tmp.Write(b)
	if err == nil {
		err = placeFile(tmp, dest)
	}
	if err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return "", err
	}
	return plexRefPrefix + file, nil
}

// PlexImage returns the path of an imported image, by its file name. It is
// ErrBadImage for a name that may not be served (decided before the disk is
// touched), and ErrImageUnavailable when there is no such image.
func (c *ImageCache) PlexImage(file string) (string, error) {
	if !ValidPlexImage(file) {
		return "", ErrBadImage
	}
	path := filepath.Join(c.dir, plexDir, file)
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return "", ErrImageUnavailable
	}
	return path, nil
}
