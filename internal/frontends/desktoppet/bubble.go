package desktoppet

import (
	"image"
	"image/color"
	"math"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// BubbleResult mirrors build_bubble_image's return dict from desktop_pet_v2.py.
type BubbleResult struct {
	Image   *image.RGBA
	TailTip image.Point // bottom-center of the tail, in bubble-image coords
}

// candidateFonts lists system CJK-capable TrueType/TrueType Collection fonts.
// Mirrors _load_default_font in desktop_pet_v2.py.
var candidateFonts = []string{
	`C:\Windows\Fonts\msyh.ttc`,
	`C:\Windows\Fonts\simsun.ttc`,
	`C:\Windows\Fonts\simhei.ttf`,
	`C:\Windows\Fonts\arial.ttf`,
	`/System/Library/Fonts/PingFang.ttc`,
	`/System/Library/Fonts/Supplemental/Arial Unicode.ttf`,
	`/usr/share/fonts/truetype/noto/NotoSansCJK-Regular.ttc`,
	`/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc`,
	`/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc`,
}

// loadFace tries to load a TrueType face at the given pixel size.
// Returns nil if no system font is found.
func loadFace(size float64) font.Face {
	for _, p := range candidateFonts {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		// Try collection first (.ttc)
		if col, err := opentype.ParseCollection(data); err == nil {
			if col.NumFonts() > 0 {
				f, err := col.Font(0)
				if err != nil {
					continue
				}
				face, err := opentype.NewFace(f, &opentype.FaceOptions{
					Size: size,
					DPI:  96,
				})
				if err == nil {
					return face
				}
			}
		}
		// Try single font (.ttf)
		if f, err := opentype.Parse(data); err == nil {
			face, err := opentype.NewFace(f, &opentype.FaceOptions{
				Size: size,
				DPI:  96,
			})
			if err == nil {
				return face
			}
		}
	}
	return nil
}

var turnRe = regexp.MustCompile(`(?i)^\s*🔄?\s*Turn\s+(\d+)\s*$`)

// normalizeBubbleText cleans Turn markers.
// Mirrors _normalize_bubble_text in desktop_pet_v2.py.
func normalizeBubbleText(text string) string {
	text = strings.TrimSpace(text)
	lines := strings.Split(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), "\n")
	if len(lines) > 0 {
		if m := turnRe.FindStringSubmatch(lines[0]); m != nil {
			rest := strings.TrimSpace(strings.Join(lines[1:], " "))
			if rest != "" {
				return "Turn " + m[1] + ": " + rest
			}
			return "Turn " + m[1] + ":"
		}
	}
	text = strings.ReplaceAll(text, "🔄 Turn", "Turn")
	text = strings.ReplaceAll(text, "🔄", "")
	return strings.TrimSpace(text)
}

// measureText returns the advance width of s in pixels using face.
// Falls back to character-count × approxW when face is nil.
func measureText(face font.Face, s string, approxW int) int {
	if face != nil {
		return fixed.Int26_6.Ceil((&font.Drawer{Face: face}).MeasureString(s))
	}
	return utf8.RuneCountInString(s) * approxW
}

// wrapText breaks text into lines that fit within maxW pixels.
// Mirrors _wrap_text_for_width in desktop_pet_v2.py.
func wrapText(face font.Face, text string, maxW, approxCharW int) []string {
	text = normalizeBubbleText(text)
	if text == "" {
		return []string{""}
	}
	paragraphs := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var lines []string
	for _, para := range paragraphs {
		if para == "" {
			lines = append(lines, "")
			continue
		}
		runes := []rune(para)
		current := ""
		for _, ch := range runes {
			candidate := current + string(ch)
			if current != "" && measureText(face, candidate, approxCharW) > maxW {
				lines = append(lines, current)
				current = string(ch)
			} else {
				current = candidate
			}
		}
		if current != "" {
			lines = append(lines, current)
		}
	}
	if len(lines) == 0 {
		return []string{""}
	}
	return lines
}

// drawRoundedRect draws a filled+outlined rounded rectangle on img.
func drawRoundedRect(img *image.RGBA, r image.Rectangle, radius int, fill, outline color.RGBA) {
	cx := [4]int{r.Min.X + radius, r.Max.X - 1 - radius, r.Max.X - 1 - radius, r.Min.X + radius}
	cy := [4]int{r.Min.Y + radius, r.Min.Y + radius, r.Max.Y - 1 - radius, r.Max.Y - 1 - radius}

	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			// Check if inside the rounded rect
			inCorner := false
			for k := 0; k < 4; k++ {
				dx := x - cx[k]
				dy := y - cy[k]
				// Only care about the quadrant belonging to this corner
				qx := (k == 1 || k == 2) // right half
				qy := (k == 2 || k == 3) // bottom half
				if (x < cx[0]) == !qx && (y < cy[0]) == !qy {
					if float64(dx*dx+dy*dy) > float64(radius*radius) {
						inCorner = true
					}
					break
				}
			}
			if inCorner {
				continue
			}
			img.SetRGBA(x, y, fill)
		}
	}
	// Draw outline on the boundary
	drawRoundedRectOutline(img, r, radius, outline)
}

func drawRoundedRectOutline(img *image.RGBA, r image.Rectangle, radius int, c color.RGBA) {
	// Horizontal edges
	for x := r.Min.X + radius; x < r.Max.X-radius; x++ {
		img.SetRGBA(x, r.Min.Y, c)
		img.SetRGBA(x, r.Max.Y-1, c)
	}
	// Vertical edges
	for y := r.Min.Y + radius; y < r.Max.Y-radius; y++ {
		img.SetRGBA(r.Min.X, y, c)
		img.SetRGBA(r.Max.X-1, y, c)
	}
	// Corner arcs
	centers := [4][2]int{
		{r.Min.X + radius, r.Min.Y + radius},
		{r.Max.X - 1 - radius, r.Min.Y + radius},
		{r.Max.X - 1 - radius, r.Max.Y - 1 - radius},
		{r.Min.X + radius, r.Max.Y - 1 - radius},
	}
	for _, ctr := range centers {
		for deg := 0; deg < 360; deg++ {
			rad := float64(deg) * math.Pi / 180
			x := ctr[0] + int(math.Round(float64(radius)*math.Cos(rad)))
			y := ctr[1] + int(math.Round(float64(radius)*math.Sin(rad)))
			if x >= r.Min.X && x < r.Max.X && y >= r.Min.Y && y < r.Max.Y {
				img.SetRGBA(x, y, c)
			}
		}
	}
}

// fillTriangle fills a triangle with solid color (for the speech-bubble tail).
func fillTriangle(img *image.RGBA, p0, p1, p2 image.Point, c color.RGBA) {
	minY := p0.Y
	if p1.Y < minY {
		minY = p1.Y
	}
	if p2.Y < minY {
		minY = p2.Y
	}
	maxY := p0.Y
	if p1.Y > maxY {
		maxY = p1.Y
	}
	if p2.Y > maxY {
		maxY = p2.Y
	}
	pts := [3]image.Point{p0, p1, p2}
	sign := func(a, b, p image.Point) int {
		v := (b.X-a.X)*(p.Y-a.Y) - (b.Y-a.Y)*(p.X-a.X)
		if v > 0 {
			return 1
		}
		if v < 0 {
			return -1
		}
		return 0
	}
	for y := minY; y <= maxY; y++ {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
			p := image.Point{x, y}
			s0 := sign(pts[0], pts[1], p)
			s1 := sign(pts[1], pts[2], p)
			s2 := sign(pts[2], pts[0], p)
			if (s0 >= 0 && s1 >= 0 && s2 >= 0) || (s0 <= 0 && s1 <= 0 && s2 <= 0) {
				img.SetRGBA(x, y, c)
			}
		}
	}
}

// BuildBubble creates a speech-bubble RGBA image for the given message.
// Mirrors build_bubble_image in desktop_pet_v2.py.
// maxW is the target bubble width in pixels.
func BuildBubble(message string, maxW int) *BubbleResult {
	message = normalizeBubbleText(message)
	if message == "" {
		return nil
	}

	const (
		radius      = 10
		tailH       = 16 // triangle tail height
		padX        = 10
		padTopBot   = 8
		fontSize    = 14.0
		approxCharW = 14 // fallback char width when no font
	)

	face := loadFace(fontSize)

	var lineH int
	var ascent int
	if face != nil {
		m := face.Metrics()
		lineH = m.Height.Ceil()
		ascent = m.Ascent.Ceil()
	} else {
		lineH = int(fontSize) + 4
		ascent = int(fontSize)
	}

	textAreaW := maxW - 2*padX - 4
	if textAreaW < 40 {
		textAreaW = 40
	}

	lines := wrapText(face, message, textAreaW, approxCharW)

	// Limit lines
	maxLines := 5
	if len(lines) > maxLines {
		last := lines[maxLines-1]
		ellipsis := "…"
		for utf8.RuneCountInString(last) > 0 && measureText(face, last+ellipsis, approxCharW) > textAreaW {
			runes := []rune(last)
			last = string(runes[:len(runes)-1])
		}
		lines = append(lines[:maxLines-1], last+ellipsis)
	}

	textH := len(lines)*lineH + 2
	bubbleH := textH + 2*padTopBot + 4
	if bubbleH < 40 {
		bubbleH = 40
	}

	// Measure actual max line width to possibly shrink bubble
	actualW := 60
	for _, l := range lines {
		w := measureText(face, l, approxCharW) + 2*padX + 4
		if w > actualW {
			actualW = w
		}
	}
	if actualW > maxW {
		actualW = maxW
	}
	if actualW < 80 {
		actualW = 80
	}

	imgW := actualW
	imgH := bubbleH + tailH

	img := image.NewRGBA(image.Rect(0, 0, imgW, imgH))

	fillC := color.RGBA{255, 255, 255, 255}
	borderC := color.RGBA{80, 80, 80, 255}
	textC := color.RGBA{32, 32, 32, 255}

	// Draw rounded rectangle body
	drawRoundedRect(img, image.Rect(2, 2, imgW-2, bubbleH-2), radius, fillC, borderC)

	// Draw tail triangle pointing down-center
	tailMidX := imgW / 2
	tp0 := image.Point{tailMidX - 10, bubbleH - 4}
	tp1 := image.Point{tailMidX + 10, bubbleH - 4}
	tp2 := image.Point{tailMidX, imgH - 2}
	fillTriangle(img, tp0, tp1, tp2, fillC)
	// outline the tail sides
	for i := 0; i < 20; i++ {
		t := float64(i) / 20
		x0 := int(float64(tp0.X)*(1-t) + float64(tp2.X)*t)
		y0 := int(float64(tp0.Y)*(1-t) + float64(tp2.Y)*t)
		img.SetRGBA(x0, y0, borderC)
		x1 := int(float64(tp1.X)*(1-t) + float64(tp2.X)*t)
		y1 := int(float64(tp1.Y)*(1-t) + float64(tp2.Y)*t)
		img.SetRGBA(x1, y1, borderC)
	}

	// Draw text
	startY := padTopBot + ascent + 4
	for _, line := range lines {
		if line == "" {
			startY += lineH
			continue
		}
		lineW := measureText(face, line, approxCharW)
		x := (imgW - lineW) / 2
		if x < padX {
			x = padX
		}
		if face != nil {
			d := &font.Drawer{
				Dst:  img,
				Src:  image.NewUniform(textC),
				Face: face,
				Dot:  fixed.P(x, startY),
			}
			d.DrawString(line)
		} else {
			// Fallback: draw a simple gray bar (no font available)
			for bx := x; bx < x+lineW && bx < imgW; bx++ {
				for by := startY - ascent; by < startY+lineH-ascent && by < imgH; by++ {
					img.SetRGBA(bx, by, textC)
				}
			}
		}
		startY += lineH
	}

	return &BubbleResult{
		Image:   img,
		TailTip: image.Point{X: tailMidX, Y: imgH - 2},
	}
}
