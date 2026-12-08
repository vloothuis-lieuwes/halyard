package main

import (
	"strings"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

// The showcase pages are static: posters move into a hero picture, and
// headlines into display type (swift/MATCH.md section 8).

type poster struct{ id, title, subtitle, palette, symbol, text string }

var posters = []poster{
	{"dawn", "First Light", "Ridge trail, 5:40", "dusk", "mountain.2.fill", "The ridge catches the sun a full minute before the valley does."},
	{"tide", "Slack Tide", "Harbour mouth", "ocean", "sailboat.fill", "For a few minutes the water stops moving and the boats point every way."},
	{"moss", "Moss Garden", "After the rain", "forest", "leaf.fill", "Forty kinds of green, and every one of them wet."},
	{"ember", "Last Embers", "Camp, night two", "ember", "flame.fill", "Someone always stays up to watch the fire go out."},
	{"orbit", "Night Orbit", "Long exposure", "mono", "moon.stars.fill", "Three hours of sky in one frame, turning around the pole."},
	{"gust", "Crosswind", "Kite beach", "ocean", "wind", "The wind came from the side all afternoon."},
}

type story struct{ id, title, kicker, palette, text string }

var stories = []story{
	{"type", "The Shape of Letters", "Typography", "ember", "Display type is drawn for size: what looks delicate at 72 points falls apart at 12."},
	{"color", "Colour Moves", "Motion", "dusk", "A slow shift in hue can make a still page feel alive, if it never asks for attention."},
	{"grid", "Under the Grid", "Layout", "forest", "Every good page has a grid you never notice until someone breaks it."},
	{"night", "Designing for Night", "Dark mode", "mono", "Dark mode is not inverted light mode; shadows have to go somewhere."},
}

func showcasePage(path string, caps manifest.Caps) (*halyard.Page, bool) {
	switch {
	case path == "/gallery":
		p := &halyard.Page{Halyard: halyard.Version, Path: path, Title: "Gallery", Position: "1"}
		for _, x := range posters {
			p.Blocks = append(p.Blocks, x.block(caps, "card"))
		}
		p.Actions = []halyard.Action{{ID: "open", Kind: halyard.KindOpen, Label: "Open", To: "/poster/{id}", Scope: halyard.Scope{Level: halyard.LevelBlock}}}
		return p, true
	case strings.HasPrefix(path, "/poster/"):
		for _, x := range posters {
			if "/poster/"+x.id == path {
				p := &halyard.Page{Halyard: halyard.Version, Path: path, Title: x.title, Subject: x.id, Position: "1"}
				hero := x.block(caps, "hero")
				if hero.Type == "tasks.poster@1" {
					hero.Props["shots"] = x.shots()
				}
				p.Blocks = []halyard.Block{hero,
					{ID: x.id + "/about", Type: "halyard.entry@1", Label: "About this picture", Props: halyard.Props{"text": x.text}}}
				return p, true
			}
		}
	case path == "/stories":
		p := &halyard.Page{Halyard: halyard.Version, Path: path, Title: "Stories", Position: "1"}
		for _, x := range stories {
			p.Blocks = append(p.Blocks, x.block(caps, "line"))
		}
		p.Actions = []halyard.Action{{ID: "open", Kind: halyard.KindOpen, Label: "Read", To: "/story/{id}", Scope: halyard.Scope{Level: halyard.LevelBlock}}}
		return p, true
	case strings.HasPrefix(path, "/story/"):
		for _, x := range stories {
			if "/story/"+x.id == path {
				p := &halyard.Page{Halyard: halyard.Version, Path: path, Title: x.title, Subject: x.id, Position: "1"}
				p.Blocks = []halyard.Block{x.block(caps, "display"),
					{ID: x.id + "/text", Type: "halyard.entry@1", Label: "In short", Props: halyard.Props{"text": x.text}}}
				return p, true
			}
		}
	}
	return nil, false
}

func (x poster) block(caps manifest.Caps, size string) halyard.Block {
	b := halyard.Block{ID: x.id, Label: x.title, Match: "poster:" + x.id}
	if caps.Has("tasks.poster@1") {
		b.Type = "tasks.poster@1"
		b.Props = halyard.Props{"subtitle": x.subtitle, "palette": x.palette, "symbol": x.symbol, "size": size}
		if caps.Has("tasks.parallax@1") {
			b.Decor = []halyard.Decoration{{Name: "tasks.parallax@1"}}
		}
		return b
	}
	b.Type = "halyard.entry@1"
	b.Props = halyard.Props{"text": x.subtitle}
	return b
}

// shots are more pictures of a poster's series, for its slideshow.
func (x poster) shots() []any {
	shot := func(palette, symbol, caption string) any {
		return map[string]any{"palette": palette, "symbol": symbol, "caption": caption}
	}
	return []any{
		shot(x.palette, "camera.macro", x.title+", close up"),
		shot("mono", x.symbol, x.title+", in black and white"),
		shot("ember", "sparkles", x.title+", last light"),
	}
}

func (x story) block(caps manifest.Caps, size string) halyard.Block {
	b := halyard.Block{ID: x.id, Label: x.title, Match: "story:" + x.id}
	if caps.Has("tasks.headline@1") {
		b.Type = "tasks.headline@1"
		b.Props = halyard.Props{"kicker": x.kicker, "palette": x.palette, "size": size}
		return b
	}
	b.Type = "halyard.entry@1"
	b.Props = halyard.Props{"fields": []any{map[string]any{"label": "Topic", "value": x.kicker}}}
	return b
}

// isShowcase reports whether path is a showcase page; they never change.
func isShowcase(path string) bool {
	for _, p := range []string{"/gallery", "/stories", "/poster/", "/story/"} {
		if path == p || (strings.HasSuffix(p, "/") && strings.HasPrefix(path, p)) {
			return true
		}
	}
	return false
}
