package hud

import "testing"

// Auto steps up at 1440 rows; a fixed choice is used as chosen
// (DESIGN_INTERFACE_HUD_INPUT "Modern UI scale").
func TestChromeScale(t *testing.T) {
	cases := []struct {
		pref    int
		screenH int32
		want    int32
	}{
		{0, 480, 1}, {0, 1080, 1}, {0, 1439, 1},
		{0, 1440, 2}, {0, 2159, 2},
		{0, 2160, 3}, {0, 2879, 3},
		{0, 2880, 4}, {0, 4320, 4},
		{1, 2880, 1},
		{2, 720, 2}, {2, 1350, 2},
		{3, 2160, 3}, {4, 2880, 4},
		{5, 2880, 4},
	}
	for _, c := range cases {
		if got := ChromeScale(c.pref, c.screenH, 4); got != c.want {
			t.Errorf("ChromeScale(%d, %d, 4) = %d, want %d", c.pref, c.screenH, got, c.want)
		}
	}
}

// Over a whole surface, Auto also keeps the bars beside a magnified rail at
// least 512 virtual columns wide; a chosen size applies regardless.
func TestSurfaceChromeScale(t *testing.T) {
	cases := []struct {
		pref          int
		screenW, rows int32
		want          int32
	}{
		{0, 1920, 1080, 1}, {0, 2560, 1440, 2},
		{0, 3840, 2160, 3}, {0, 5120, 2880, 4},
		{0, 1281, 1440, 2}, {0, 1280, 1440, 1}, // (1280-257)/2 = 511 columns
		{0, 1922, 2160, 3}, {0, 1921, 2160, 2}, // (1921-386)/3 = 511 columns
		{2, 1280, 1440, 2}, {4, 1920, 1080, 4}, {1, 5120, 2880, 1},
	}
	for _, c := range cases {
		if got := SurfaceChromeScale(c.pref, c.screenW, c.rows, 4); got != c.want {
			t.Errorf("SurfaceChromeScale(%d, %d, %d, 4) = %d, want %d", c.pref, c.screenW, c.rows, got, c.want)
		}
	}
}

func TestCursorScale(t *testing.T) {
	cases := []struct {
		pref    int
		screenH int32
		want    int32
	}{
		{0, 480, 1}, {0, 1080, 1}, {0, 1439, 1},
		{0, 1440, 2}, {0, 2159, 2},
		{0, 2160, 3}, {0, 2879, 3},
		{0, 2880, 4}, {0, 4320, 4},
		{1, 2880, 1}, {5, 2880, 5}, {6, 2880, 6}, {9, 2880, 6},
	}
	for _, c := range cases {
		if got := CursorScale(c.pref, c.screenH, 4, 6); got != c.want {
			t.Errorf("CursorScale(%d, %d, 4, 6) = %d, want %d", c.pref, c.screenH, got, c.want)
		}
	}
}
