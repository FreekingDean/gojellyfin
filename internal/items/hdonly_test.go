package items

import (
	"context"
	"errors"
	"slices"
	"testing"
)

type held struct {
	path, video, audio string
	height             int32
}

var hdOnlyCases = []struct {
	name    string
	copies  []held
	ceiling int32
	want    string
	change  Change
	refused bool
	resized bool
}{
	{
		name:   "a 1080p copy wins over a 4K one that plays untouched",
		copies: []held{{"/uhd.mkv", "h264", "aac", 2160}, {"/hd.mkv", "h264", "aac", 1080}},
		want:   "/hd.mkv",
		change: ChangeNone,
	},
	{
		name:   "a 1080p copy needing its audio converted wins over a 4K one",
		copies: []held{{"/uhd.mkv", "h264", "aac", 2160}, {"/hd.mkv", "h264", "ac3", 1080}},
		want:   "/hd.mkv",
		change: ChangeAudio,
	},
	{
		name:    "a title held only in 4K is encoded down where the ceiling allows",
		copies:  []held{{"/uhd.mkv", "h264", "aac", 2160}},
		ceiling: 2160,
		want:    "/uhd.mkv",
		change:  ChangeVideo,
		resized: true,
	},
	{
		name:    "a title held only in 4K is refused under the default ceiling",
		copies:  []held{{"/uhd.mkv", "hevc", "eac3", 2160}},
		refused: true,
	},
	{
		name:   "a 720p copy is left alone",
		copies: []held{{"/sd.mkv", "h264", "aac", 720}},
		want:   "/sd.mkv",
		change: ChangeNone,
	},
}

func TestService_SourceForHDOnly(t *testing.T) {
	ctx := context.Background()

	for _, tc := range hdOnlyCases {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newFixture(t)
			if tc.ceiling > 0 {
				fixture.service.EncodeAtMost(tc.ceiling)
			}
			film := fixture.film(t, "movie:hd-only:"+tc.name)
			for _, each := range tc.copies {
				fixture.copy(t, film, each.path, each.video, each.audio, each.height)
			}

			can := chrome
			can.HDOnly = true
			plan, err := fixture.service.SourceFor(ctx, film, can)
			if tc.refused {
				if !errors.Is(err, ErrNoPlayable) {
					t.Fatalf("err = %v, want %v", err, ErrNoPlayable)
				}

				return
			}
			if err != nil {
				t.Fatalf("nothing was chosen: %v", err)
			}
			if plan.Source.Path != tc.want || plan.Change != tc.change {
				t.Errorf("chose %q with %v, want %q with %v", plan.Source.Path, plan.Change, tc.want, tc.change)
			}
			if resized := slices.Contains(plan.Reasons, ReasonResolution); resized != tc.resized {
				t.Errorf("resolution among the reasons = %v, want %v", resized, tc.resized)
			}
		})
	}
}

func TestAboveHD(t *testing.T) {
	for _, tc := range []struct {
		name          string
		width, height int32
		want          bool
	}{
		{name: "2160p", width: 3840, height: 2160, want: true},
		{name: "a 4K scope crop", width: 3840, height: 1600, want: true},
		{name: "1080p", width: 1920, height: 1080},
		{name: "1080p padded to 1088", width: 1920, height: 1088},
		{name: "a 1080p ultrawide", width: 2560, height: 1080},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := ripped("mkv", "hevc", tc.height, "aac")
			source.Streams[0].Width = &tc.width
			if got := AboveHD(source); got != tc.want {
				t.Errorf("above HD = %v, want %v", got, tc.want)
			}
		})
	}
}
