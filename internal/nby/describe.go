// Package nby uploads torrents to NordicBytes (NBy) through its API, the
// way NORViNE's devine upload does: the release name, what it is (category,
// type, resolution, season and episode), TMDB and IMDb IDs from the NFO,
// the NFO itself, and a MediaInfo report.
package nby

import (
	"regexp"
	"strconv"
	"strings"
)

// NBy's IDs (from the site's search form).
const (
	CategoryMovie = 1
	CategoryTV    = 2

	TypeFullDisc = 1
	TypeRemux    = 2
	TypeEncode   = 3
	TypeWEBDL    = 4
	TypeOther    = 15

	ResolutionOther = 10
)

// Resolutions maps "1080p" and the like to NBy's IDs.
var Resolutions = map[string]int{
	"4320p": 1, "2160p": 2, "1080p": 3, "1080i": 4, "720p": 5,
	"576p": 6, "576i": 7, "480p": 8, "480i": 9,
}

// Types are NBy's type names, for showing.
var Types = map[int]string{
	TypeFullDisc: "Full Disc", TypeRemux: "Remux", TypeEncode: "Encode",
	TypeWEBDL: "WEB-DL", 5: "WEBRip", 6: "HDTV", TypeOther: "Andet",
}

// Description is what Stim works out about a release before uploading it.
type Description struct {
	Name         string `json:"name"` // as it will be on NBy
	CategoryID   int    `json:"categoryId"`
	TypeID       int    `json:"typeId"`
	ResolutionID int    `json:"resolutionId"`
	Resolution   string `json:"resolution"` // "1080p"; "" when unknown
	// Season and Episode are set for TV only: a season pack has episode 0,
	// a pack of every season (COMPLETE, S01-S05, S00) season 0.
	Season  *int `json:"season,omitempty"`
	Episode *int `json:"episode,omitempty"`
	IMDB    int  `json:"imdb"`
	TMDB    int  `json:"tmdb"`
}

var (
	seasonRe    = regexp.MustCompile(`(?i)(?:^|[ ._-])S(\d{1,4})(?:E(\d{1,4}))?(?:[-E]+(?:S?\d{1,4}))*(?:[ ._-]|$)`)
	seasonsRe   = regexp.MustCompile(`(?i)(?:^|[ ._-])S\d{1,4}-S\d{1,4}(?:[ ._-]|$)`)
	completeRe  = regexp.MustCompile(`(?i)(?:^|[ ._-])COMPLETE(?:[ ._-]|$)`)
	resRe       = regexp.MustCompile(`(?i)(?:^|[ ._-])(4320p|2160p|1080p|1080i|720p|576p|576i|480p|480i)(?:[ ._-]|$)`)
	imdbRe      = regexp.MustCompile(`tt(\d{5,9})`)
	tmdbRe      = regexp.MustCompile(`https?://(?:www\.)?themoviedb\.org/(tv|movie)/(\d+)`)
	tvTitleRe   = regexp.MustCompile(`(?i)^(.*?)([ .](?:S\d{1,4}E\d{1,3}(?:E\d{1,3})?|S\d{1,4}(?:-S\d{1,4})?)[ .].*)$`)
	yearTitleRe = regexp.MustCompile(`^(.*?)([ .]\d{4}[ .].*)$`)
)

// Describe works a release out from its name, its NFO and the video's
// resolution from MediaInfo (width and height in pixels, interlaced or not;
// zero when unknown). norTitle writes Aa/Ae/Oe in the title of Norwegian
// and Danish releases as Å/Æ/Ø, as devine does for NBy.
func Describe(name, nfo string, width, height int, interlaced, norTitle bool) Description {
	d := Description{Name: name, CategoryID: CategoryMovie}

	switch {
	case seasonsRe.MatchString(name), completeRe.MatchString(name), strings.Contains(strings.ToUpper(name), ".S00"):
		d.CategoryID = CategoryTV
		zero := 0
		d.Season, d.Episode = &zero, &zero
	default:
		if m := seasonRe.FindStringSubmatch(name); m != nil {
			d.CategoryID = CategoryTV
			s, _ := strconv.Atoi(m[1])
			e := 0
			if m[2] != "" {
				e, _ = strconv.Atoi(m[2])
			}
			d.Season, d.Episode = &s, &e
		}
	}

	d.TypeID = typeOf(name)

	if res := resolutionOf(width, height, interlaced); res != "" {
		d.Resolution = res
	} else if m := resRe.FindStringSubmatch(name); m != nil {
		d.Resolution = strings.ToLower(m[1])
	}
	if id, ok := Resolutions[d.Resolution]; ok {
		d.ResolutionID = id
	} else {
		d.ResolutionID = ResolutionOther
	}

	if m := imdbRe.FindStringSubmatch(nfo); m != nil {
		d.IMDB, _ = strconv.Atoi(m[1])
	}
	if m := tmdbRe.FindStringSubmatch(nfo); m != nil {
		d.TMDB, _ = strconv.Atoi(m[2])
	}

	upper := strings.ToUpper(name)
	if norTitle && (strings.Contains(upper, "NORWEGIAN") || strings.Contains(upper, "DANISH")) {
		d.Name = NorTitle(name)
	}
	return d
}

// typeOf follows devine's rules for NBy's type.
func typeOf(name string) int {
	n := strings.ToLower(name)
	has := func(re string) bool { return regexp.MustCompile(re).MatchString(n) }
	web := has(`(web-dl|[ .]web[ .])`)
	remux := has(`remux`)
	bluray := has(`(blu-ray|bluray)`)
	h264 := has(`h[ .]?264`)
	x264 := has(`x[ .]?264`)
	x265 := has(`x[ .]?265`)
	av1 := has(`.av1`)
	switch {
	case web:
		return TypeWEBDL
	case remux || (h264 && bluray):
		return TypeRemux
	case bluray && !x264 && !x265 && !av1:
		return TypeFullDisc
	case has(`(pal|ntsc)`) && has(`dvd`) && !x264 && !x265:
		return TypeFullDisc
	case has(`(bdrip|blu-ray|bluray|brrip|dvdrip|hdtv|webrip)`):
		return TypeEncode
	}
	return TypeOther
}

// resolutionOf names a video's resolution from its size, as devine does:
// by width, which survives cropping, with the height as a fallback.
func resolutionOf(width, height int, interlaced bool) string {
	if width <= 0 && height <= 0 {
		return ""
	}
	near := func(a, b, within int) bool { return a-b <= within && b-a <= within }
	h := height
	switch {
	case near(width, 7680, 400):
		h = 4320
	case near(width, 3840, 200):
		h = 2160
	case near(width, 1920, 200):
		h = 1080
	case near(width, 1280, 200):
		h = 720
	}
	if h <= 0 {
		return ""
	}
	suffix := "p"
	if interlaced {
		suffix = "i"
	}
	return strconv.Itoa(h) + suffix
}

// NorTitle writes Aa, Ae and Oe in the title part of a release name as Å,
// Æ and Ø, the way devine names Norwegian and Danish releases on NBy:
// "Naeste.Bjergetape.S01E03…" becomes "Næste.Bjergetape.S01E03…". Only the
// title before the season or year changes.
func NorTitle(name string) string {
	replace := strings.NewReplacer("Aa", "Å", "aa", "å", "Ae", "Æ", "ae", "æ", "Oe", "Ø", "oe", "ø").Replace
	m := tvTitleRe.FindStringSubmatch(name)
	if m == nil {
		m = yearTitleRe.FindStringSubmatch(name)
	}
	if m == nil {
		return replace(name)
	}
	return replace(m[1]) + m[2]
}
