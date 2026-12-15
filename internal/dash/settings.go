package dash

import (
	"fmt"
	"strconv"
	"strings"
)

// Settings say which windows were open and where the dashboard was. They are
// saved in %APPDATA%\PcTemp\dash.txt as "dash bar x y w h" (flags 0 or 1,
// physical pixels), apart from pos.txt, whose format the Rust version shares.
type Settings struct {
	// Dash and Bar say whether the dashboard and the mini bar are open.
	Dash, Bar bool
	// HasBounds is false until the dashboard has been placed once.
	HasBounds  bool
	X, Y, W, H int
}

// DefaultSettings open the dashboard alone, wherever Windows puts it.
var DefaultSettings = Settings{Dash: true}

// ParseSettings reads dash.txt; anything missing or unreadable is the default.
// One view always shows, so neither (an unreadable file) is read as the
// default too.
func ParseSettings(text string) Settings {
	f := strings.Fields(text)
	s := DefaultSettings
	if len(f) < 2 {
		return s
	}
	s.Dash, s.Bar = f[0] != "0", f[1] != "0"
	if !s.Dash && !s.Bar {
		s.Dash = true
	}
	if len(f) >= 6 {
		var n [4]int
		for i := range n {
			v, err := strconv.Atoi(f[2+i])
			if err != nil {
				return s
			}
			n[i] = v
		}
		if n[2] > 0 && n[3] > 0 {
			s.X, s.Y, s.W, s.H, s.HasBounds = n[0], n[1], n[2], n[3], true
		}
	}
	return s
}

// String is the dash.txt form.
func (s Settings) String() string {
	b := func(v bool) int {
		if v {
			return 1
		}
		return 0
	}
	if !s.HasBounds {
		return fmt.Sprintf("%d %d", b(s.Dash), b(s.Bar))
	}
	return fmt.Sprintf("%d %d %d %d %d %d", b(s.Dash), b(s.Bar), s.X, s.Y, s.W, s.H)
}
