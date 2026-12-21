package main

import (
	"context"
	"errors"
	"testing"
)

func TestDrawProperties(t *testing.T) {
	for _, v := range []struct {
		n      int32
		class  string
		on, ok bool
	}{
		{1, "", true, true}, {0, "", false, true}, {2, "", false, false},
		{-1, "Button", false, false},
		{-1, "w-11 h-6 rounded-full bg-bg-active", false, true},
		{-1, "rounded-full bg-accent w-11 h-6", true, true},
		{-1, "w-11 h-6 rounded-full hover:bg-accent", false, false},
		{-1, "w-11 h-6 rounded-full bg-bg-active bg-accent", false, false},
	} {
		if on, ok := drawProperty(v.n, v.class); on != v.on || ok != v.ok {
			t.Fatal(v)
		}
	}
}

func renderSwitch(w, h, dx, dy int, track, thumb uint32, side int) switchPatch {
	width, height := w+2*(h/4), h+2*(h/2)
	p := switchPatch{make([]uint32, width*height), width, height}
	for i := range p.pixels {
		x, y := i%width-h/4-dx, i/width-h/2-dy
		p.pixels[i] = uint32(i*7919) & 0xffffff
		cy := y - h/2
		left, right := h/2, w-h/2
		cx := x - min(right, max(x, left))
		if 4*(cy*cy+cx*cx) <= h*h {
			p.pixels[i] = track
			d := x - []int{left, right, w / 2}[side]
			if 9*(d*d+cy*cy) <= h*h {
				p.pixels[i] = thumb
			}
		}
	}
	return p
}

func TestSwitchWallpaperAndScaling(t *testing.T) {
	for _, h := range []int{20, 24, 29, 36, 37, 48, 72, 96} {
		w := (44*h + 12) / 24
		for _, d := range []int{-h / 3, 0, h / 3} {
			for _, v := range []struct {
				side         int
				track, thumb uint32
			}{
				{0, 0xd1d8e1, 0xffffff}, {0, 0x333441, 0xf2f2f2}, {0, 0xabb7c0, 0xd6e1ef},
				{1, 0x008949, 0xffffff}, {1, 0xfae0e0, 0x151526}, {1, 0x375373, 0xe8dfe7},
			} {
				p := renderSwitch(w, h, d/3, d, v.track, v.thumb, v.side)
				if on, ok := p.classify(w, h); !ok || on != (v.side == 1) {
					t.Fatal(h, d, v, on, ok)
				}
			}
		}
	}
}
func TestSwitchRejectsAmbiguousFrames(t *testing.T) {
	for _, p := range []switchPatch{
		{}, renderSwitch(66, 36, 0, 0, 0xffffff, 0xffffff, 0),
		renderSwitch(66, 36, 0, 0, 0xd1d8e1, 0xffffff, 2),
		renderSwitch(66, 36, 0, 0, 0xffffff, 0x222222, 0),
		renderSwitch(66, 36, 0, 0, 0xececec, 0xeeeeee, 0),
	} {
		if _, ok := p.classify(66, 36); ok {
			t.Fatal("ambiguous state accepted")
		}
	}
}
func TestSidebarNavigation(t *testing.T) {
	window := rect{0, 0, 2048, 1274}
	if !navCandidate("设置", window, rect{14, 1215, 254, 1260}) ||
		!navCandidate("调试", window, rect{14, 411, 254, 456}) ||
		navCandidate("调试", window, rect{724, 120, 790, 158}) ||
		navCandidate("设置", window, rect{0, 0, 0, 0}) {
		t.Fatal("sidebar geometry")
	}
	attempts, clicks := 0, 0
	failed := errors.New("invoke result unknown")
	err := waitNav(context.Background(), 0, func() (func() error, error) {
		attempts++
		if attempts < 4 {
			return nil, errors.New("loading")
		}
		return func() error { clicks++; return failed }, nil
	})
	if attempts != 4 || clicks != 1 || !errors.Is(err, failed) {
		t.Fatal(attempts, clicks, err)
	}
}

func TestNavigationCaption(t *testing.T) {
	label := rect{55, 1230, 89, 1250}
	if !enclosesCaption(rect{14, 1215, 254, 1260}, label) ||
		enclosesCaption(rect{14, 1169, 254, 1214}, label) ||
		enclosesCaption(rect{0, 0, 268, 1274}, label) {
		t.Fatal("wrong caption owner")
	}
}
