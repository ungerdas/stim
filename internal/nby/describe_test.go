package nby

import "testing"

const nfo = `Title......: Bakeskolen
IMDb.......: https://www.imdb.com/title/tt0086143
TMDB.......: https://www.themoviedb.org/tv/331766
TVDB.......: https://www.thetvdb.com/series/bakeskolen`

func ptr(n int) *int { return &n }

func TestDescribe(t *testing.T) {
	for _, tc := range []struct {
		name            string
		w, h            int
		interlaced      bool
		wantName        string
		cat, typ, res   int
		season, episode *int
	}{
		{"Bakeskolen.S01.NORWEGiAN.1080p.TV2.WEB-DL.H.264-NORViNE", 1920, 1080, false,
			"Bakeskolen.S01.NORWEGiAN.1080p.TV2.WEB-DL.H.264-NORViNE", CategoryTV, TypeWEBDL, 3, ptr(1), ptr(0)},
		{"Naeste.Bjergetape.S01E03.DANiSH.1080p.WEB-DL.H.264-NORViNE", 1920, 800, false,
			"Næste.Bjergetape.S01E03.DANiSH.1080p.WEB-DL.H.264-NORViNE", CategoryTV, TypeWEBDL, 3, ptr(1), ptr(3)},
		{"Small.Prophets.S01E04.NORDiC.2160p.ATV.WEB-DL.DDP5.1.DV.HDR.H.265-NORViNE", 3840, 1608, false,
			"Small.Prophets.S01E04.NORDiC.2160p.ATV.WEB-DL.DDP5.1.DV.HDR.H.265-NORViNE", CategoryTV, TypeWEBDL, 2, ptr(1), ptr(4)},
		{"Lost.S01-S06.NORDiC.1080p.DSNP.WEB-DL.H.264-NORViNE", 1920, 1080, false,
			"Lost.S01-S06.NORDiC.1080p.DSNP.WEB-DL.H.264-NORViNE", CategoryTV, TypeWEBDL, 3, ptr(0), ptr(0)},
		{"Frankenstein.1910.1080p.WEB-DL.mp4", 0, 0, false,
			"Frankenstein.1910.1080p.WEB-DL.mp4", CategoryMovie, TypeWEBDL, 3, nil, nil},
		{"Terminator.2.1991.2160p.UHD.BluRay.REMUX.DV.HDR.HEVC-GRP", 3840, 2160, false,
			"Terminator.2.1991.2160p.UHD.BluRay.REMUX.DV.HDR.HEVC-GRP", CategoryMovie, TypeRemux, 2, nil, nil},
		{"Some.Show.S02E01.NORWEGiAN.576i.HDTV.x264-GRP", 720, 576, true,
			"Some.Show.S02E01.NORWEGiAN.576i.HDTV.x264-GRP", CategoryTV, TypeEncode, 7, ptr(2), ptr(1)},
	} {
		d := Describe(tc.name, nfo, tc.w, tc.h, tc.interlaced, true)
		if d.Name != tc.wantName || d.CategoryID != tc.cat || d.TypeID != tc.typ || d.ResolutionID != tc.res {
			t.Errorf("%s: got %+v", tc.name, d)
		}
		if (d.Season == nil) != (tc.season == nil) || (d.Season != nil && (*d.Season != *tc.season || *d.Episode != *tc.episode)) {
			t.Errorf("%s: season %v episode %v", tc.name, d.Season, d.Episode)
		}
		if d.IMDB != 86143 || d.TMDB != 331766 {
			t.Errorf("%s: ids %d %d", tc.name, d.IMDB, d.TMDB)
		}
	}
	// Without the Norwegian letters option, the name stays.
	if d := Describe("Naeste.Bjergetape.S01E03.DANiSH.1080p.WEB-DL.H.264-NORViNE", "", 0, 0, false, false); d.Name != "Naeste.Bjergetape.S01E03.DANiSH.1080p.WEB-DL.H.264-NORViNE" || d.TMDB != 0 {
		t.Errorf("got %+v", d)
	}
	// Only the title part changes.
	if got := NorTitle("Haakon.Og.Aase.2019.NORWEGiAN.1080p.WEB-DL.AAC2.0.H.264-NORViNE"); got != "Håkon.Og.Åse.2019.NORWEGiAN.1080p.WEB-DL.AAC2.0.H.264-NORViNE" {
		t.Errorf("NorTitle = %s", got)
	}
}
