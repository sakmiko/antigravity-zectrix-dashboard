package render

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/png"
	"math"
	"strings"
	"time"

	"github.com/sakmiko/antigravity-zectrix-dashboard/internal/predictor"
)

const (
	DisplayWidth  = 400
	DisplayHeight = 300
)

type FrameResult struct {
	PNG       []byte
	SHA256Hex string
	Width     int
	Height    int
}

type pillLayout struct {
	label     string
	x         int
	y         int
	w         int
	h         int
	textColor uint8
	textX     int
	textY     int
	tracking  int
}

type poolCardSpec struct {
	name      string
	x         int
	isGemini  bool
	pool5H    predictor.PoolPrediction
	pool7D    predictor.PoolPrediction
	highlight bool
}

// RenderDashboard renders a high-contrast 400x300 e-paper dashboard tailored for
// ZECTRIX NOTE4 displays using Departure Mono (SIL OFL 1.1) integer-grid pixel fonts,
// pure black-and-white visual hierarchy (zero muddy mid-grays), unified 10-segment
// progress gauges for both 5H and 7D quotas, and a clean tier + email footer.
func RenderDashboard(fc *predictor.Forecast, loc *time.Location) (*FrameResult, error) {
	if loc == nil {
		loc = time.UTC
	}
	w, h := DisplayWidth, DisplayHeight
	canvas := make([]float64, w*h)
	for i := range canvas {
		canvas[i] = 255.0
	}

	// 1. Header: ANTIGRAVITY (left) + Status Dot + Date & Clock (right)
	syncStr := fc.UpdatedAt.In(loc).Format("01/02 15:04")
	syncW := measureGridFont(syncStr, Mono8x11Bold, 2)
	dotCX := float64(388 - syncW - 11)
	if fc.Stale {
		blendSDFCircle(canvas, w, h, dotCX, 14.5, 4.0, 2.0, 255, 0, 0.7)
	} else {
		blendSDFCircle(canvas, w, h, dotCX, 14.5, 3.8, 0, 0, 0, 0.7)
	}

	// Resolve per-pool weekly quotas with fallback to global Weekly if needed
	gemWk := fc.GeminiWeekly
	if !gemWk.Available && fc.Weekly.Available {
		gemWk = fc.Weekly
	}
	claWk := fc.ClaudeWeekly
	if !claWk.Available && fc.Weekly.Available {
		claWk = fc.Weekly
	}

	cards := []poolCardSpec{
		{
			name:      "GEMINI",
			x:         12,
			isGemini:  true,
			pool5H:    fc.Gemini,
			pool7D:    gemWk,
			highlight: isBottleneckPool(fc, "GEMINI"),
		},
		{
			name:      "CLAUDE",
			x:         205,
			isGemini:  false,
			pool5H:    fc.Claude,
			pool7D:    claWk,
			highlight: isBottleneckPool(fc, "CLAUDE"),
		},
	}

	// 2. Dual Side-by-Side Instrument Cards (y=36..256, h=220, w=183 each)
	statusPills := make([]pillLayout, len(cards))
	for i, c := range cards {
		cw := 183.0
		ch := 220.0
		cy := 36.0
		borderW := 1.5
		if c.highlight {
			borderW = 2.4
		}
		// Pure black crisp outline on pure white background for maximum e-ink legibility
		blendSDFRoundedRectBorder(canvas, w, h, float64(c.x), cy, cw, ch, 7.0, borderW, 255, 0)

		// Crisp pure-black card header bottom rule (y=64)
		for px := c.x + 2; px <= c.x+int(cw)-3; px++ {
			canvas[64*w+px] = 0
		}

		// Custom pure-black geometric brand icon
		iconCX := float64(c.x) + 16.0
		iconCY := 50.5
		if c.isGemini {
			drawGeminiStar(canvas, w, h, iconCX, iconCY, 6.2, 0)
		} else {
			drawClaudeSpark(canvas, w, h, iconCX, iconCY, 6.0, 0)
		}

		// Pool health status pill on right of card header
		stLabel, stInvert := poolHealthStatus(c.pool5H, c.pool7D)
		stTrack := 2
		stW := measureGridFont(stLabel, Mono7x10Bold, stTrack) + 10
		stX := c.x + int(cw) - 10 - stW
		stY := 43
		stH := 15
		sp := pillLayout{
			label:    stLabel,
			x:        stX,
			y:        stY,
			w:        stW,
			h:        stH,
			textX:    stX + 5,
			textY:    stY + 3,
			tracking: stTrack,
		}
		if stInvert {
			blendSDFRoundedRect(canvas, w, h, float64(sp.x), float64(sp.y), float64(sp.w), float64(sp.h), 3.0, 0)
			sp.textColor = 255
		} else {
			blendSDFRoundedRectBorder(canvas, w, h, float64(sp.x), float64(sp.y), float64(sp.w), float64(sp.h), 3.0, 1.4, 255, 0)
			sp.textColor = 0
		}
		statusPills[i] = sp

		// 5H section badge (crisp black-outlined pill, x=c.x+10, y=72)
		blendSDFRoundedRectBorder(canvas, w, h, float64(c.x+10), 72, 22, 14, 3.0, 1.4, 255, 0)

		// 5H unified 10-segment crisp B&W gauge (x=c.x+10, y=134, w=163, h=11)
		pct5H := 0.0
		if c.pool5H.Available {
			pct5H = c.pool5H.RemainingPct / 100.0
		}
		blendContinuousBarBW(canvas, w, h, float64(c.x+10), 134, 163, 11, pct5H)

		// Crisp pure-black dotted divider separating 5H and 7D (y=156)
		for px := c.x + 10; px <= c.x+172; px++ {
			if ((px - (c.x + 10)) % 6) < 2 {
				canvas[156*w+px] = 0
			}
		}

		// 7D Weekly inverted solid-black badge (x=c.x+10, y=165)
		blendSDFRoundedRect(canvas, w, h, float64(c.x+10), 165, 22, 14, 3.0, 0)

		// 7D unified 10-segment crisp B&W gauge (x=c.x+10, y=233, w=163, h=11)
		pct7D := 0.0
		if c.pool7D.Available {
			pct7D = c.pool7D.RemainingPct / 100.0
		}
		blendContinuousBarBW(canvas, w, h, float64(c.x+10), 233, 163, 11, pct7D)
	}

	// 3. Crisp Structural Rules (Header & Footer)
	for px := 12; px <= 388; px++ {
		canvas[28*w+px] = 0
		canvas[29*w+px] = 0
		canvas[264*w+px] = 0
		canvas[265*w+px] = 0
	}

	// 4. Footer Left: Subscription Tier Badge (moved from top header)
	var tierBadge *pillLayout
	if tier := strings.ToUpper(strings.TrimSpace(fc.PlanTier)); tier != "" {
		track := 2
		tw := measureGridFont(tier, Mono7x10Bold, track)
		bx := 12
		by := 273
		bw := tw + 14
		bh := 17
		textColor := uint8(0)
		switch tier {
		case "ULTRA":
			blendSDFRoundedRectBorder(canvas, w, h, float64(bx), float64(by), float64(bw), float64(bh), 4.0, 1.3, 255, 0)
			blendSDFRoundedRect(canvas, w, h, float64(bx)+2.5, float64(by)+2.5, float64(bw)-5, float64(bh)-5, 2.5, 0)
			textColor = 255
		case "PRO":
			blendSDFRoundedRect(canvas, w, h, float64(bx), float64(by), float64(bw), float64(bh), 3.5, 0)
			textColor = 255
		case "PLUS":
			blendSDFRoundedRectBorder(canvas, w, h, float64(bx), float64(by), float64(bw), float64(bh), 3.5, 1.6, 255, 0)
			textColor = 0
		case "FREE":
			blendSDFRoundedRectBorder(canvas, w, h, float64(bx), float64(by), float64(bw), float64(bh), 3.5, 1.2, 255, 0)
			textColor = 0
		default:
			blendSDFRoundedRectBorder(canvas, w, h, float64(bx), float64(by), float64(bw), float64(bh), 3.5, 1.4, 255, 0)
			textColor = 0
		}
		tierBadge = &pillLayout{
			label:    tier,
			x:        bx,
			y:        by,
			w:        bw,
			h:        bh,
			textColor: textColor,
			textX:    bx + 7,
			textY:    by + 4,
			tracking: track,
		}
	}

	// 5. Quantize graphic layer to 16-level e-ink grayscale
	frame := make([]uint8, w*h)
	for i, v := range canvas {
		frame[i] = quantize16Gray(v)
	}

	// 6. Composite 100% pure-ink Departure Mono pixel typography
	// Header
	drawGridFontBold(frame, w, h, 12, 7, "ANTIGRAVITY", Mono8x11Bold, 0, 3)
	drawGridFontRight(frame, w, h, 388, 7, syncStr, Mono8x11Bold, 0, 2)

	// Dual Pool Cards Typography
	for i, c := range cards {
		leftX := c.x + 10
		rightX := c.x + 173

		// Card Header: Pool Name (Departure Mono 2x) + Status Badge
		drawGridFont(frame, w, h, c.x+27, 43, c.name, Mono8x11Bold, 0, 2)
		sp := statusPills[i]
		drawGridFont(frame, w, h, sp.textX, sp.textY, sp.label, Mono7x10Bold, sp.textColor, sp.tracking)

		// 5H Rolling Section
		drawGridFont(frame, w, h, leftX+5, 75, "5H", Mono7x10Bold, 0, 2)
		drawGridFontRight(frame, w, h, rightX, 76, "RST "+formatResetClock(c.pool5H.ResetAt, loc), Mono7x10Bold, 0, 1)

		drawPct(frame, w, h, leftX, 94, c.pool5H.RemainingPct, c.pool5H.Available, HeroDigits20x30, 0, 1, 3)
		drawGridFontRight(frame, w, h, rightX, 95, "RESET IN", Mono7x10Bold, 0, 1)
		drawGridFontRight(frame, w, h, rightX, 108, formatResetCountdownCompact(c.pool5H.ResetAt, fc.UpdatedAt, c.pool5H.Available), Mono8x11Bold, 0, 1)

		// 7D Weekly Section
		drawGridFont(frame, w, h, leftX+5, 168, "7D", Mono7x10Bold, 255, 2)
		drawGridFontRight(frame, w, h, rightX, 169, "RST "+formatWeeklyResetDateTime(c.pool7D.ResetAt, loc, c.pool7D.Available), Mono7x10Bold, 0, 1)

		drawPct(frame, w, h, leftX, 195, c.pool7D.RemainingPct, c.pool7D.Available, MedDigits15x22, 0, 1, 2)
		drawGridFontRight(frame, w, h, rightX, 191, "RESET IN", Mono7x10Bold, 0, 1)
		drawGridFontRight(frame, w, h, rightX, 204, formatResetCountdownCompact(c.pool7D.ResetAt, fc.UpdatedAt, c.pool7D.Available), Mono8x11Bold, 0, 1)
	}

	// Footer: Tier Badge (left) + Account Email (right-aligned)
	emailMaxPx := 376
	if tierBadge != nil {
		drawGridFont(frame, w, h, tierBadge.textX, tierBadge.textY, tierBadge.label, Mono7x10Bold, tierBadge.textColor, tierBadge.tracking)
		emailMaxPx = 388 - (tierBadge.x + tierBadge.w + 14)
	}
	acctLabel := formatAccountLabel(fc.AccountEmail, emailMaxPx)
	drawGridFontRight(frame, w, h, 388, 278, acctLabel, Mono7x10Bold, 0, 1)

	// Encode 8-bit Grayscale PNG + SHA-256 hash of pixel buffer
	sum := sha256.Sum256(frame)
	img := &image.Gray{
		Pix:    frame,
		Stride: w,
		Rect:   image.Rect(0, 0, w, h),
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return &FrameResult{
		PNG:       buf.Bytes(),
		SHA256Hex: hex.EncodeToString(sum[:]),
		Width:     w,
		Height:    h,
	}, nil
}

// drawGeminiStar renders a crisp 4-pointed astroid sparkle icon via analytic SDF.
func drawGeminiStar(canvas []float64, w, h int, cx, cy, r, color float64) {
	pad := int(math.Ceil(r + 2))
	x0 := max(0, int(math.Floor(cx))-pad)
	x1 := min(w, int(math.Ceil(cx))+pad+1)
	y0 := max(0, int(math.Floor(cy))-pad)
	y1 := min(h, int(math.Ceil(cy))+pad+1)
	p := 0.62
	for py := y0; py < y1; py++ {
		dy := math.Abs(float64(py) - cy)
		for px := x0; px < x1; px++ {
			dx := math.Abs(float64(px) - cx)
			val := math.Pow(dx, p) + math.Pow(dy, p)
			dist := (math.Pow(val, 1.0/p) - r) * 0.85
			if val == 0 {
				dist = -r
			}
			alpha := clampF(0.5-dist/0.8, 0, 1)
			if alpha > 0 {
				idx := py*w + px
				canvas[idx] = canvas[idx]*(1-alpha) + color*alpha
			}
		}
	}
}

// drawClaudeSpark renders a crisp 6-ray geometric sunburst icon via SDF line segments.
func drawClaudeSpark(canvas []float64, w, h int, cx, cy, r, color float64) {
	angles := []float64{0, math.Pi / 3.0, 2.0 * math.Pi / 3.0}
	for _, a := range angles {
		dx := math.Cos(a) * r
		dy := math.Sin(a) * r
		blendSDFCurve(canvas, w, h, []Pt{
			{X: cx - dx, Y: cy - dy},
			{X: cx + dx, Y: cy + dy},
		}, 1.9, color, 0.7)
	}
	blendSDFCircle(canvas, w, h, cx, cy, 2.2, 0, color, color, 0.7)
}

// blendContinuousBarBW draws a crisp continuous pure-black/pure-white rounded progress bar.
// A 1.4px pure-black outer frame with a pure-white track and inset solid-black fill keeps
// edges razor-sharp on weak-grayscale e-paper displays.
func blendContinuousBarBW(canvas []float64, w, h int, x, y, bw, bh, pct float64) {
	pct = clampF(pct, 0, 1)
	r := bh / 2.0
	blendSDFRoundedRectBorder(canvas, w, h, x, y, bw, bh, r, 1.4, 255, 0)
	if pct <= 0.005 {
		return
	}
	inset := 2.4
	iw := bw - 2*inset
	ih := bh - 2*inset
	if iw <= 0 || ih <= 0 {
		return
	}
	ir := ih / 2.0
	fw := math.Max(ih, iw*pct)
	if fw > iw {
		fw = iw
	}
	blendSDFRoundedRect(canvas, w, h, x+inset, y+inset, fw, ih, ir, 0)
}

func poolHealthStatus(p5, p7 predictor.PoolPrediction) (string, bool) {
	if !p5.Available && !p7.Available {
		return "N/A", false
	}
	minPct := 100.0
	if p5.Available && p5.RemainingPct < minPct {
		minPct = p5.RemainingPct
	}
	if p7.Available && p7.RemainingPct < minPct {
		minPct = p7.RemainingPct
	}
	if minPct <= 0.5 {
		return "OUT", true
	}
	if minPct < 45.0 {
		return "LOW", true
	}
	if minPct >= 99.5 {
		return "FULL", false
	}
	return "OK", false
}

func isBottleneckPool(fc *predictor.Forecast, name string) bool {
	if fc == nil || !fc.Bottleneck.Available {
		return false
	}
	if !strings.EqualFold(fc.Bottleneck.Name, name) {
		return false
	}
	return fc.Bottleneck.RemainingPct < 50.0
}


func formatResetClock(t time.Time, loc *time.Location) string {
	if t.IsZero() {
		return "--:--"
	}
	return t.In(loc).Format("15:04")
}

func formatWeeklyResetDateTime(t time.Time, loc *time.Location, ok bool) string {
	if !ok || t.IsZero() {
		return "--/-- --:--"
	}
	return t.In(loc).Format("01/02 15:04")
}

func formatResetCountdownCompact(resetAt, now time.Time, ok bool) string {
	if !ok || resetAt.IsZero() {
		return "--"
	}
	d := resetAt.Sub(now)
	if d <= 0 {
		return "SOON"
	}
	return strings.ReplaceAll(predictor.FormatDurationCompact(d), " ", "")
}

func formatAccountLabel(email string, maxPx int) string {
	s := strings.ToUpper(strings.TrimSpace(email))
	if s == "" {
		s = "CPA ACCOUNT"
	}
	if measureGridFont(s, Mono7x10Bold, 1) <= maxPx {
		return s
	}
	runes := []rune(s)
	for len(runes) > 3 {
		runes = runes[:len(runes)-1]
		cand := string(runes) + "..."
		if measureGridFont(cand, Mono7x10Bold, 1) <= maxPx {
			return cand
		}
	}
	return s
}

// drawGridFontBold renders a crisp 1px horizontally thickened bitmap string for headers.
func drawGridFontBold(frame []uint8, w, h, x, y int, text string, font map[rune][]string, color uint8, tracking int) int {
	drawGridFont(frame, w, h, x, y, text, font, color, tracking)
	return drawGridFont(frame, w, h, x+1, y, text, font, color, tracking)
}

// drawPct renders a percentage value with an extra horizontal gap before the '%' glyph.
func drawPct(frame []uint8, w, h, x, y int, pct float64, ok bool, font map[rune][]string, color uint8, tracking, pctGap int) {
	if !ok {
		nx := drawGridFont(frame, w, h, x, y, "--", font, color, tracking)
		drawGridFont(frame, w, h, nx+pctGap, y, "%", font, color, tracking)
		return
	}
	numStr := fmt.Sprintf("%d", int(math.Round(clampF(pct, 0, 100))))
	nx := drawGridFont(frame, w, h, x, y, numStr, font, color, tracking)
	drawGridFont(frame, w, h, nx+pctGap, y, "%", font, color, tracking)
}
