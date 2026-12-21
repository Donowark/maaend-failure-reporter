package main

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// MXU's SwitchButton is currently a plain button. Prefer an actual ToggleState
// when available, then exact, mutually exclusive SwitchButton class tokens.
func drawProperty(toggle int32, class string) (bool, bool) {
	if toggle == 0 || toggle == 1 {
		return toggle == 1, true
	}
	if toggle != -1 {
		return false, false
	}
	tokens := map[string]bool{}
	for _, v := range strings.Fields(class) {
		tokens[v] = true
	}
	if !tokens["w-11"] || !tokens["h-6"] || !tokens["rounded-full"] ||
		tokens["bg-accent"] == tokens["bg-bg-active"] {
		return false, false
	}
	return tokens["bg-accent"], true
}

// Use only the local contrast between the disc, its rim and the other end
// of the same track. No preset theme, wallpaper or accent RGB is required.
// RGB and BGR work equally well because channel order is immaterial.
func colorDiff(a, b uint32) int {
	d := 0
	for i := 0; i < 3; i++ {
		v := int(a&255) - int(b&255)
		d = max(d, v, -v)
		a >>= 8
		b >>= 8
	}
	return d
}

type switchPatch struct {
	pixels        []uint32
	width, height int
}

// UIA bounding boxes may be slightly displaced from the composited frame.
// Search a small margin, never another row. MXU uses a 16px disc in a 44×24
// track. A consistent inner disc and outer ring must agree with the other end.
func (p switchPatch) classify(w, h int) (bool, bool) {
	if h < 15 || h > 120 || 10*w < 16*h || 10*w > 21*h ||
		p.width != w+2*(h/4) || p.height != h+2*(h/2) || len(p.pixels) != p.width*p.height {
		return false, false
	}
	at := func(x, y int) uint32 { return p.pixels[y*p.width+x] }
	step := max(1, h/16)
	var seen [2]bool
	for dy := -h / 2; dy <= h/2; dy += step {
		y := 2*(h/2) + dy
		for dx := -h / 4; dx <= h/4; dx += step {
			left := h/4 + h/2 + dx
			right := left + w - h
			a, b := at(left, y), at(right, y)
			contrast := colorDiff(a, b)
			if contrast < 17 {
				continue
			}
			tolerance := min(40, max(10, contrast/4))
			for side, x := range [2]int{left, right} {
				disc, track := a, b
				if side == 1 {
					disc, track = b, a
				}
				// Off always has a lighter thumb. On may have a dark thumb
				// on a light accent. Never treat that as an off state.
				if side == 0 && brightness(disc) <= brightness(track) {
					continue
				}
				inner, ring, other := 0, 0, 0
				for _, u := range [][2]int{{100, 0}, {87, 50}, {50, 87}, {0, 100}, {-50, 87}, {-87, 50}, {-100, 0}, {-87, -50}, {-50, -87}, {0, -100}, {50, -87}, {87, -50}} {
					ix, iy := u[0]*h/440, u[1]*h/440
					ox, oy := u[0]*h/240, u[1]*h/240
					if colorDiff(at(x+ix, y+iy), disc) <= tolerance {
						inner++
					}
					if colorDiff(at(x+ox, y+oy), track) <= tolerance {
						ring++
					}
					if colorDiff(at(left+right-x+ix, y+iy), track) <= tolerance {
						other++
					}
				}
				if inner >= 11 && ring >= 10 && other >= 11 {
					seen[side] = true
				}
			}
		}
	}
	return seen[1], seen[0] != seen[1]
}

// Retry discovery only. A successful lookup is invoked once, even if UIA
// returns an error after dispatch. Never double-click during page transitions.
func waitNav(ctx context.Context, interval time.Duration, find func() (func() error, error)) error {
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		invoke, err := find()
		if err == nil {
			return invoke()
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("等待导航控件超时：%w", err)
		case <-time.After(interval):
		}
	}
}

func navCandidate(name string, window, b rect) bool {
	w, h := window.right-window.left, window.bottom-window.top
	if w <= 0 || h <= 0 || b.right <= b.left || b.bottom <= b.top {
		return false
	}
	x, y := (b.left+b.right)/2-window.left, (b.top+b.bottom)/2-window.top
	if x < 0 || y < 0 || x >= w || y >= h {
		return false
	}
	switch name {
	case "设置":
		// MXU can also use a horizontal tab bar instead of the left rail.
		return y >= h*2/3 && x < w/3 || y < h/4
	case "调试":
		return x < w/3
	}
	return false
}

func brightness(c uint32) int {
	return int(c&255) + int(c>>8&255) + int(c>>16&255)
}

func enclosesCaption(button, caption rect) bool {
	h := caption.bottom - caption.top
	return h > 0 && caption.right > caption.left && button.bottom-button.top <= 4*h &&
		button.left <= caption.left && button.right >= caption.right &&
		button.top <= caption.top && button.bottom >= caption.bottom
}
