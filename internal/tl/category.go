package tl

import (
	"regexp"
	"strings"
)

// Category IDs on TorrentLeech.
const (
	MovieCam         = 8
	MovieTS          = 9
	MovieDVDRip      = 11
	MovieDVD         = 12
	MovieBluray      = 13
	MovieBlurayRip   = 14
	MovieDocumentary = 29
	MovieForeign     = 36
	MovieWEB         = 37
	MovieHDRip       = 43
	Movie4K          = 47
	TVEpisodes       = 26
	TVBoxsets        = 27
	TVEpisodesHD     = 32
	TVForeign        = 44
	Anime            = 34
)

// Category is a TorrentLeech category, named as on the site.
type Category struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// Categories are the ones a release can be uploaded to, films first.
var Categories = []Category{
	{Movie4K, "Movies: 4K"},
	{MovieBluray, "Movies: Bluray"},
	{MovieBlurayRip, "Movies: BlurayRip"},
	{MovieWEB, "Movies: WEBRip"},
	{MovieHDRip, "Movies: HDRip"},
	{MovieDVD, "Movies: DVD-R"},
	{MovieDVDRip, "Movies: DVDRip/DVDScreener"},
	{MovieDocumentary, "Movies: Documentary"},
	{MovieForeign, "Movies: Foreign"},
	{MovieCam, "Movies: Cam"},
	{MovieTS, "Movies: TS/TC"},
	{TVEpisodesHD, "TV: Episodes HD"},
	{TVEpisodes, "TV: Episodes"},
	{TVBoxsets, "TV: Boxsets"},
	{TVForeign, "TV: Foreign"},
	{Anime, "Anime"},
}

// Known tells whether id is one of Categories.
func Known(id int) bool {
	for _, c := range Categories {
		if c.ID == id {
			return true
		}
	}
	return false
}

// Description is what Stim works out for TorrentLeech.
type Description struct {
	Category int    `json:"category"`
	IMDB     string `json:"imdb,omitempty"` // films only
}

var (
	reWeb     = regexp.MustCompile(`(web-dl|webrip|[ .]web[ .])`)
	reRemux   = regexp.MustCompile(`remux`)
	reBluray  = regexp.MustCompile(`(blu-ray|bluray)`)
	reH264    = regexp.MustCompile(`h[ .]?264`)
	reX264    = regexp.MustCompile(`x[ .]?264`)
	reX265    = regexp.MustCompile(`x[ .]?265`)
	reAV1     = regexp.MustCompile(`.av1`)
	rePalNtsc = regexp.MustCompile(`(pal|ntsc)`)
	reDVD     = regexp.MustCompile(`dvd`)
	reEncode  = regexp.MustCompile(`(bdrip|blu-ray|bluray|brrip|dvdrip|hdtv|webrip)`)
	reVHS     = regexp.MustCompile(`\.vhs\.`)
	reIMDB    = regexp.MustCompile(`tt\d{5,9}`)
)

// Height is the video's height as devine counts it: from the width, which
// holds up when the picture is cropped (1920 pixels wide is 1080).
func Height(width, height int) int {
	near := func(w, by int) bool { return width >= w-by && width <= w+by }
	switch {
	case near(7680, 400):
		return 4320
	case near(3840, 200):
		return 2160
	case near(1920, 200):
		return 1080
	case near(1280, 200):
		return 720
	}
	return height
}

// Describe picks the category as devine upload does: anything not in
// English goes to Foreign; English films by source and resolution, English
// TV as episodes (HD from 720p) or boxsets. tv says the release is TV,
// episode that it is a single episode, english that its first audio track
// is in English.
func Describe(name, nfo string, tv, episode, english bool, width, height int) Description {
	h := Height(width, height)
	if tv {
		switch {
		case !english:
			return Description{Category: TVForeign}
		case !episode:
			return Description{Category: TVBoxsets}
		case h >= 720:
			return Description{Category: TVEpisodesHD}
		default:
			return Description{Category: TVEpisodes}
		}
	}
	d := Description{IMDB: reIMDB.FindString(nfo)}
	if !english {
		d.Category = MovieForeign
		return d
	}
	t := []byte(strings.ToLower(name))
	is := func(re *regexp.Regexp) bool { return re.Match(t) }
	switch {
	case h == 2160:
		d.Category = Movie4K
	case is(reWeb):
		d.Category = MovieWEB
	case is(reRemux) && is(reDVD):
		d.Category = MovieDVD
	case is(reRemux) || (is(reH264) && is(reBluray)):
		d.Category = MovieBluray
	case is(reBluray) && !is(reRemux) && !is(reX264) && !is(reX265) && !is(reAV1):
		d.Category = MovieBluray // a full disc
	case is(rePalNtsc) && is(reDVD) && !is(reX264) && !is(reX265):
		d.Category = MovieDVD // a full disc
	case (is(reEncode) && is(reDVD)) || is(reVHS):
		d.Category = MovieDVDRip
	default:
		d.Category = MovieBlurayRip
	}
	return d
}
