package client

import (
	"testing"

	"github.com/nanolathe-gg/nanolathe/formats"
	"github.com/nanolathe-gg/nanolathe/internal/audio"
	"github.com/nanolathe-gg/nanolathe/internal/camera"
	"github.com/nanolathe-gg/nanolathe/internal/frame"
)

func TestCommittedStatusEventReachesMessageLines(t *testing.T) {
	b := &frame.Buffer{}
	f := b.BeginWrite()
	f.Events = append(f.Events, frame.EventView{
		Kind: frame.EventKindStatus, Tick: 7, Source: 3,
		StatusKind: 7, StatusText: "Can't build", StatusClass: 1,
	})
	if err := b.Publish(7); err != nil {
		t.Fatal(err)
	}
	a := audio.NewService(nil)
	a.Queue.Register(3, nil, "ARMADA", true)
	c := &Client{buffer: b, messages: *frame.NewMessageRing(), screenChat: 0}
	c.SetAudioService(a)
	c.TickAudio()
	lines := c.MessageLines()
	if len(lines) != 1 || lines[0].Text != "ARMADA: Can't build" || lines[0].SourceUnit != 3 {
		t.Fatalf("message lines = %#v", lines)
	}
	c.TickAudio() // drawing the same committed frame must not duplicate it
	if got := len(c.MessageLines()); got != 1 {
		t.Fatalf("duplicate committed event produced %d lines", got)
	}
}

// The online and replay overlays reserve the physical message column,
// including magnified rail regions under Modern UI scale.
func TestMessageColumnBottomMatchesDrawnChromeGeometry(t *testing.T) {
	for _, chrome := range []camera.ChromeInsets{{}, {Left: 257}, {Left: 257, Top: 64}} {
		c := &Client{cam: &camera.Camera{Chrome: chrome}, messageFNT: &formats.FNT{Height: 12}, messages: *frame.NewMessageRing()}
		if c.MessageColumnBottom() != 0 {
			t.Fatal("empty message column reserved overlay space")
		}
		c.messages.Append("first", 1, 0, 10, 0)
		c.messages.Append("second", 1, 0, 10, 0)
		c.drawMessageLines()
		var recorded messageGlyphCollector
		c.list.Replay(&recorded)
		left, top, _ := c.cam.ChromeInset()
		if len(recorded.runs) != 2 || recorded.runs[0].X != left+10 || recorded.runs[0].Y != top+20 {
			t.Fatalf("chrome %+v: drawn message column = %+v", chrome, recorded.runs)
		}
		if len(c.list.WorldSpaces()) != 0 {
			t.Fatalf("1x message column emitted chrome region markers: %+v", c.list.WorldSpaces())
		}
		wantBottom := int(recorded.runs[1].Y) + int(c.messageFNT.Height)
		if got := c.MessageColumnBottom(); got != wantBottom {
			t.Fatalf("chrome %+v: overlay boundary %d, drawn column bottom %d", chrome, got, wantBottom)
		}
	}

	for _, scale := range []int32{2, 3, 4} {
		chrome := camera.ChromeInsets{Left: 129*scale - 1, Top: camera.OriginY * scale, Bottom: camera.OriginY * scale}
		c := &Client{
			width: 1280 * int(scale), height: 720 * int(scale),
			cam: &camera.Camera{Chrome: chrome}, messageFNT: &formats.FNT{Height: 12},
			messages: *frame.NewMessageRing(),
		}
		c.SetMessageRegion(ChromeRegion{Scale: scale})
		c.drawMessageLines()
		if len(c.list.WorldSpaces()) != 0 {
			t.Fatalf("%dx empty message column emitted chrome markers", scale)
		}
		c.messages.Append("first", 1, 0, 10, 0)
		c.messages.Append("second", 1, 0, 10, 0)
		c.drawMessageLines()
		var recorded messageGlyphCollector
		c.list.Replay(&recorded)
		if len(recorded.runs) != 2 || recorded.runs[0].X != 138 || recorded.runs[0].Y != 52 || recorded.runs[1].Y != 64 {
			t.Fatalf("%dx virtual message column = %+v, want (138,52) and (138,64)", scale, recorded.runs)
		}
		spaces := c.list.WorldSpaces()
		if len(spaces) != 2 || !spaces[0].Begin || !spaces[0].Chrome || spaces[0].Factor != float32(scale) || spaces[1].Begin {
			t.Fatalf("%dx chrome markers = %+v", scale, spaces)
		}
		wantBottom := (52 + 2*12) * int(scale)
		if got := c.MessageColumnBottom(); got != wantBottom {
			t.Fatalf("%dx MessageColumnBottom = %d, want physical %d", scale, got, wantBottom)
		}
	}
}
