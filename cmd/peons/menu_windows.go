package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
	"golang.org/x/sys/windows"
)

// layeredMenu : une fenêtre du menu du clic droit, superposée comme l'étiquette (même
// police, même acrylique, même cadre), mais qui reçoit la souris : son fond n'est jamais
// tout à fait transparent (un pixel d'alpha nul laisserait passer le clic). Elle ne prend
// jamais le focus.
type layeredMenu struct {
	idx     int // menuMain ou menuSub
	hwnd    uintptr
	dib     dibSection
	img     *image.RGBA
	rows    []image.Rectangle
	face    font.Face
	faceF   float64
	shown   bool
	acrylic bool
}

var (
	menuClass sync.Once
	menuProc  = windows.NewCallback(menuWndProc)
	// menuHwnds : les fenêtres du menu, pour que leur procédure sache laquelle est visée.
	menuHwnds [2]uintptr
)

func newMenuWindow(idx int) menuWindow { return &layeredMenu{idx: idx} }

func menuWndProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	switch msg {
	case wmMouseActivate:
		return maNoActivate
	case wmMouseMove, wmLButtonDown, wmLButtonDblClk:
		win := -1
		for i, h := range menuHwnds {
			if h == hwnd {
				win = i
			}
		}
		if win >= 0 {
			pushMenuInput(menuInput{win: win, click: msg != wmMouseMove, pt: image.Pt(int(int16(lparam)), int(int16(lparam>>16)))})
		}
		return 0
	}
	r, _, _ := procDefWindowProc.Call(hwnd, msg, wparam, lparam)
	return r
}

func (t *layeredMenu) create() error {
	if t.hwnd != 0 {
		return nil
	}
	inst, _, _ := procGetModuleHandle.Call(0)
	cursor, _, _ := procLoadCursor.Call(0, idcArrow)
	name, _ := windows.UTF16PtrFromString("peonsMenu")
	var regErr error
	menuClass.Do(func() {
		class := wndClassEx{wndProc: menuProc, instance: inst, cursor: cursor, className: name}
		class.size = uint32(unsafe.Sizeof(class))
		if r, _, err := procRegisterClass.Call(uintptr(unsafe.Pointer(&class))); r == 0 {
			regErr = fmt.Errorf("RegisterClassEx : %w", err)
		}
	})
	if regErr != nil {
		return regErr
	}
	hwnd, _, err := procCreateWindow.Call(wsExLayered|wsExTopmost|wsExToolWindow|wsExNoActivate,
		uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(name)), wsPopup, 0, 0, 1, 1, 0, 0, inst, 0)
	if hwnd == 0 {
		return fmt.Errorf("CreateWindowEx : %w", err)
	}
	t.hwnd = hwnd
	menuHwnds[t.idx] = hwnd
	t.acrylic = enableAcrylic(hwnd, tipTint)
	return nil
}

func (t *layeredMenu) loadFace(f float64) (font.Face, error) {
	if t.face != nil && t.faceF == f {
		return t.face, nil
	}
	var tip layeredTip // même police et même corps que l'étiquette
	face, err := tip.loadFace(f)
	if err != nil {
		return nil, err
	}
	if t.face != nil {
		t.face.Close()
	}
	t.face, t.faceF = face, f
	return face, nil
}

func (t *layeredMenu) Show(p menuPanel, place func(image.Point, []image.Rectangle) image.Point) (image.Rectangle, []image.Rectangle) {
	if err := t.create(); err != nil {
		logf("menu : %v", err)
		return image.Rectangle{}, nil
	}
	f := max(1, p.scale)
	face, err := t.loadFace(f)
	if err != nil {
		logf("menu : police : %v", err)
		return image.Rectangle{}, nil
	}
	t.compose(p, face, tipUnits{f})
	w, h := t.img.Rect.Dx(), t.img.Rect.Dy()
	if t.dib.w != w || t.dib.h != h {
		t.dib.create(w, h)
	}
	for i := 0; i+3 < len(t.img.Pix); i += 4 { // RGBA prémultiplié -> BGRA prémultiplié
		t.dib.bits[i], t.dib.bits[i+1], t.dib.bits[i+2], t.dib.bits[i+3] = t.img.Pix[i+2], t.img.Pix[i+1], t.img.Pix[i], t.img.Pix[i+3]
	}
	at := place(image.Pt(w, h), t.rows)
	pt, sz, src := winPoint{int32(at.X), int32(at.Y)}, winSize{int32(w), int32(h)}, winPoint{}
	blend := blendFunction{op: 0, alpha: 255, format: 1}
	procUpdateLayered.Call(t.hwnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), t.dib.memDC,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), ulwAlpha)
	if !t.shown {
		procShowWindow.Call(t.hwnd, swShowNoActivate)
		procSetWindowPos.Call(t.hwnd, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
		t.shown = true
	}
	return image.Rect(at.X, at.Y, at.X+w, at.Y+h), t.rows
}

func (t *layeredMenu) Hide() {
	if t.hwnd != 0 && t.shown {
		procShowWindow.Call(t.hwnd, swHide)
		t.shown = false
	}
}

func (t *layeredMenu) Destroy() {
	if t.hwnd != 0 {
		procDestroyWindow.Call(t.hwnd)
		menuHwnds[t.idx] = 0
		t.hwnd = 0
	}
	t.dib.free()
	if t.face != nil {
		t.face.Close()
		t.face = nil
	}
}

var (
	menuHover  = premul(0xff, 0xff, 0xff, 0x26)
	menuDanger = premul(0xef, 0x44, 0x44, 0xff)
	// menuGlass : le fond sous l'acrylique, presque transparent mais pas tout à fait, pour
	// que la fenêtre reçoive la souris
	menuGlass = premul(0x1c, 0x1c, 0x1c, 0x01)
)

// Les petits dessins du menu, en pixels de police.
var (
	checkGlyph = []string{
		"......#",
		".....##",
		"#...##.",
		"##.##..",
		".###...",
		"..#....",
	}
	arrowGlyph = []string{
		"#...",
		"##..",
		"###.",
		"####",
		"###.",
		"##..",
		"#...",
	}
)

// Mesures du menu, en pixels de police.
const (
	menuRow    = 22 // hauteur d'une ligne (la police fait 14)
	menuPadX   = 10 // de part et d'autre du contenu d'une ligne
	menuPadY   = 4  // au-dessus de la première ligne, sous la dernière
	menuCheckW = 13 // la coche et son écart
	menuArrowW = 16 // écart et flèche
)

// compose dessine le panneau dans t.img et range ses lignes dans t.rows (sans fenêtre :
// testable).
func (t *layeredMenu) compose(p menuPanel, face font.Face, u tipUnits) {
	bw, padX, padY := u.thin(), u.px(menuPadX), u.px(menuPadY)
	arrow := false
	textW := 0
	for _, it := range p.items {
		textW = max(textW, font.MeasureString(face, it.label).Ceil())
		arrow = arrow || it.submenu
	}
	rowH := u.px(menuRow)
	arrowCol := 0
	if arrow {
		arrowCol = u.px(menuArrowW)
	}
	w := 2*(bw+padX) + u.px(menuCheckW) + textW + arrowCol
	h := 2*(bw+padY) + len(p.items)*rowH
	if t.img == nil || t.img.Rect.Dx() != w || t.img.Rect.Dy() != h {
		t.img = image.NewRGBA(image.Rect(0, 0, w, h))
	}
	fill := func(r image.Rectangle, c color.RGBA, op draw.Op) {
		draw.Draw(t.img, r, &image.Uniform{c}, image.Point{}, op)
	}
	fill(t.img.Bounds(), tipBorder, draw.Src)
	bg := tipBg
	if t.acrylic {
		bg = menuGlass
	}
	fill(t.img.Bounds().Inset(bw), bg, draw.Src)
	// un pixel de police vaut f pixels d'écran : pour une fraction, ses bords sont arrondis
	dot := func(x0, y0, px, py int, c color.RGBA) {
		x1, y1 := x0+int(math.Round(float64(px)*u.f)), y0+int(math.Round(float64(py)*u.f))
		x2, y2 := x0+int(math.Round(float64(px+1)*u.f)), y0+int(math.Round(float64(py+1)*u.f))
		fill(image.Rect(x1, y1, x2, y2), c, draw.Over)
	}
	glyph := func(x0, y0 int, g []string, c color.RGBA) {
		for py, line := range g {
			for px, ch := range line {
				if ch == '#' {
					dot(x0, y0, px, py, c)
				}
			}
		}
	}
	asc := face.Metrics().Ascent.Ceil()
	t.rows = t.rows[:0]
	for i, it := range p.items {
		r := image.Rect(bw, bw+padY+i*rowH, w-bw, bw+padY+(i+1)*rowH)
		t.rows = append(t.rows, r)
		if i == p.hover && !it.disabled {
			fill(r, menuHover, draw.Over)
		}
		col := tipText
		switch {
		case it.disabled:
			col = tipMuted
		case it.danger:
			col = menuDanger
		}
		x := r.Min.X + padX
		if it.checked {
			glyph(x+u.px(1), r.Min.Y+(rowH-u.px(len(checkGlyph)))/2, checkGlyph, col)
		}
		x += u.px(menuCheckW)
		ty := r.Min.Y + (rowH-u.px(14))/2
		d := &font.Drawer{Dst: t.img, Src: &image.Uniform{col}, Face: face, Dot: fixed.P(x, ty+asc)}
		d.DrawString(it.label)
		if it.submenu {
			glyph(r.Max.X-padX-u.px(len(arrowGlyph[0])), r.Min.Y+(rowH-u.px(len(arrowGlyph)))/2, arrowGlyph, col)
		}
	}
}

var procGetDoubleClickTime = user32.NewProc("GetDoubleClickTime")

// doubleClickTime : le délai du double-clic réglé dans Windows (500 ms par défaut).
func doubleClickTime() time.Duration {
	ms, _, _ := procGetDoubleClickTime.Call()
	if ms == 0 {
		ms = 500
	}
	return time.Duration(ms) * time.Millisecond
}

// cursorPos : le curseur, en pixels d'écran (une variable : les tests le remplacent).
var cursorPos = func() image.Point {
	var pt winPoint
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	return image.Pt(int(pt.x), int(pt.y))
}

// screenWork : la zone utilisable (sans la barre des tâches) de l'écran qui porte p.
func screenWork(p image.Point) image.Rectangle {
	if _, work, ok := monitorBounds(monitorFromPoint(p, monitorNearest)); ok {
		return work
	}
	return image.Rect(-1<<20, -1<<20, 1<<20, 1<<20)
}
