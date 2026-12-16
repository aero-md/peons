package main

import (
	"image"
	"slices"
	"time"
	"unsafe"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/sys/windows"

	"peons/assets"
	"peons/internal/avatar"
)

const (
	wsSysMenu     = 0x00080000 // le menu de la fenêtre dans la barre des tâches (Fermer)
	wsMinimizeBox = 0x00020000 // un clic sur son bouton de la barre des tâches la réduit
	wsExAppWindow = 0x00040000 // un bouton dans la barre des tâches

	// résultats de WM_NCHITTEST
	htClient  = 1
	htCaption = 2
	htBottom  = 15

	wmGetMinMaxInfo  = 0x0024
	wmKeyDown        = 0x0100
	wmChar           = 0x0102
	wmMouseWheel     = 0x020A
	wmCaptureChanged = 0x0215
	vkEscape         = 0x1B
	settingsGrip     = 5 // pixels d'art du bas de la fenêtre qui la redimensionnent

	swShow    = 5
	swRestore = 9

	iconSmall = 0
	iconBig   = 1

	hwndNoTopmost = ^uintptr(1) // (HWND)-2
)

var settingsProc = windows.NewCallback(settingsWndProc)

// minMaxInfo : MINMAXINFO.
type minMaxInfo struct {
	reserved, maxSize, maxPosition, minTrack, maxTrack winPoint
}

// openSettings ouvre la fenêtre, ou la ramène devant si elle l'est déjà.
func (a *app) openSettings() {
	if a.set != nil {
		a.set.raise()
		return
	}
	scale := a.ov.DisplayScale()
	s := &settings{a: a, scale: scale, k: pixelUnit(scale)}
	if err := s.loadFaces(); err != nil {
		logf("réglages : police : %v", err)
		s.closeFaces()
		return
	}
	clawd, err := a.char.Compose("normal", 0, "neutral")
	if err == nil {
		s.pics[picClawd], s.pics[picClawdOff] = handlePics(clawd, s.k)
	} else {
		logf("réglages : clawd des glissières : %v", err)
	}
	s.W = s.p(setW)
	// sous l'overlay, comme le panneau de l'ancienne app (ou là où il apparaîtra si caché)
	x, y := a.centerX-s.W/2, a.top+10
	if a.shown {
		ox, oy := a.ov.Position()
		x, y = ox+a.W/2-s.W/2, oy+a.H+10
	}
	// hauteur de départ : celle du contenu, plafonnée à la hauteur utile de l'écran ;
	// au-delà la fenêtre défile. Elle ne se redimensionne ensuite qu'en hauteur.
	s.refreshHook() // avant le build : la hauteur estimée dépend de l'état du hook
	s.H = s.build(time.Now())
	if _, work, ok := monitorBounds(monitorFromPoint(image.Pt(x, y), monitorNearest)); ok {
		s.H = min(s.H, work.Dy()-s.p(40))
		x = max(work.Min.X, min(x, work.Max.X-s.W))
		y = max(work.Min.Y, min(y, work.Max.Y-s.H))
	}
	// une fenêtre superposée sans cadre, comme l'étiquette : l'image est toute la fenêtre
	// (son en-tête sert de barre de titre, son bord bas se tire pour la redimensionner)
	inst, _, _ := procGetModuleHandle.Call(0)
	class, _ := windows.UTF16PtrFromString("peonsSettings")
	if !registerSettingsClass(inst, class) {
		logf("réglages : classe de fenêtre refusée")
		s.closeFaces()
		return
	}
	title, _ := windows.UTF16PtrFromString("peons — réglages")
	hwnd, _, err := procCreateWindow.Call(wsExLayered|wsExAppWindow, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)),
		wsPopup|wsSysMenu|wsMinimizeBox, uintptr(int32(x)), uintptr(int32(y)), uintptr(s.W), uintptr(s.H), 0, 0, inst, 0)
	if hwnd == 0 {
		logf("réglages : fenêtre : %v", err)
		s.closeFaces()
		return
	}
	s.hwnd = hwnd
	if tex, err := avatar.LoadImage(assets.FS, "ui/dirt.png"); err == nil { // le fond : la terre floue
		m := dirtScale * s.k
		s.backdrop = toCanvas(blurTile(tex, m, dirtBlur*float64(m)), 1)
	} else {
		logf("réglages : texture de terre : %v", err)
	}
	a.set = s // avant l'affichage : la fenêtre reçoit tout de suite ses premiers messages
	if clawd != nil {
		if s.icon = iconFromImage(clawd); s.icon != 0 {
			procSendMessage.Call(hwnd, wmSetIcon, iconBig, s.icon)
			procSendMessage.Call(hwnd, wmSetIcon, iconSmall, s.icon)
		}
	}
	var rc winRect
	procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	s.W, s.H = int(rc.right), int(rc.bottom)
	s.raise()
}

var settingsClassDone bool

func registerSettingsClass(inst uintptr, name *uint16) bool {
	if settingsClassDone {
		return true
	}
	cursor, _, _ := procLoadCursor.Call(0, idcArrow)
	class := wndClassEx{wndProc: settingsProc, instance: inst, cursor: cursor, className: name}
	class.size = uint32(unsafe.Sizeof(class))
	if r, _, _ := procRegisterClass.Call(uintptr(unsafe.Pointer(&class))); r == 0 {
		return false
	}
	settingsClassDone = true
	return true
}

// raise montre la fenêtre devant les autres. Passer un instant « toujours au-dessus »
// la place devant les fenêtres ordinaires même si Windows refuse de lui donner le
// focus ; sinon elle peut s'ouvrir derrière l'application active.
func (s *settings) raise() {
	if r, _, _ := procIsIconic.Call(s.hwnd); r != 0 {
		procShowWindow.Call(s.hwnd, swRestore)
	} else {
		procShowWindow.Call(s.hwnd, swShow)
	}
	const flags = swpNoMove | swpNoSize
	procSetWindowPos.Call(s.hwnd, hwndTopmost, 0, 0, 0, 0, flags)
	procSetWindowPos.Call(s.hwnd, hwndNoTopmost, 0, 0, 0, 0, flags)
	procSetForegroundWindow.Call(s.hwnd)
}

// present donne l'image à la fenêtre superposée (BGRA prémultiplié, alpha par pixel),
// à sa place, à sa taille.
func (s *settings) present() {
	if s.dib.memDC == 0 {
		return
	}
	sz, src := winSize{int32(s.dib.w), int32(s.dib.h)}, winPoint{}
	blend := blendFunction{op: 0, alpha: 255, format: 1}
	procUpdateLayered.Call(s.hwnd, 0, 0, uintptr(unsafe.Pointer(&sz)), s.dib.memDC,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), ulwAlpha)
}

// loadFaces crée la police de chaque style : une face par corps, partagée par les
// styles de même corps.
func (s *settings) loadFaces() error {
	px, err := pixelFont()
	if err != nil {
		return err
	}
	bySize := map[int]font.Face{}
	for i := range s.faces {
		size := styleSize[i]
		if bySize[size] == nil {
			face, err := opentype.NewFace(px, &opentype.FaceOptions{Size: float64(fontPx * size * s.k), DPI: 72, Hinting: font.HintingNone})
			if err != nil {
				return err
			}
			bySize[size] = face
		}
		s.faces[i] = bySize[size]
	}
	return nil
}

// closeFaces ferme chaque face une fois (des styles la partagent).
func (s *settings) closeFaces() {
	for i, f := range s.faces {
		if f != nil && !slices.Contains(s.faces[:i], f) {
			f.Close()
		}
	}
}

// closeSettings détruit la fenêtre et tout ce qu'elle avait alloué.
func (a *app) closeSettings() {
	s := a.set
	if s == nil {
		return
	}
	a.set = nil // les messages de la destruction ne sont plus pour elle
	procDestroyWindow.Call(s.hwnd)
	if s.icon != 0 {
		procDestroyIcon.Call(s.icon)
	}
	s.closeFaces()
	s.dib.free()
	s.canvas = nil
}

// settingsWndProc : les messages de la fenêtre de réglages. Tout tourne sur le fil
// principal, entre deux tours de la boucle, qui redessine ensuite.
func settingsWndProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	var s *settings
	if a := uiApp; a != nil && a.set != nil && a.set.hwnd == hwnd {
		s = a.set
	}
	if s != nil {
		switch msg {
		case wmClose: // détruite par la boucle, pas depuis sa propre procédure
			pendingActions.Or(actCloseSettings)
			wake()
			return 0
		case wmKeyDown:
			if wparam == vkEscape {
				if s.edit.key != "" { // Échap annule la saisie en cours, pas la fenêtre
					s.cancelEdit()
				} else {
					pendingActions.Or(actCloseSettings)
					wake()
				}
			}
			return 0
		case wmChar:
			s.typeChar(rune(wparam))
			return 0
		case wmEraseBkgnd:
			return 1
		case wmGetMinMaxInfo: // largeur figée, seule la hauteur varie
			info := (*minMaxInfo)(*(*unsafe.Pointer)(unsafe.Pointer(&lparam)))
			info.minTrack = winPoint{int32(s.p(setW)), int32(s.p(160))}
			info.maxTrack.x = int32(s.p(setW))
			return 0
		case wmNcHitTest:
			// sans cadre : l'en-tête (hors croix) déplace la fenêtre, le bas la redimensionne
			var wr winRect
			procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr)))
			pt := image.Pt(int(int16(lparam))-int(wr.left), int(int16(lparam>>16))-int(wr.top))
			switch {
			case pt.Y >= int(wr.bottom-wr.top)-s.p(settingsGrip):
				return htBottom
			case pt.Y < s.headerH() && !pt.In(s.closeRect()):
				return htCaption
			}
			return htClient
		case wmSize:
			if w, h := int(lparam&0xFFFF), int(lparam>>16&0xFFFF); w > 0 && h > 0 {
				s.W, s.H = w, h
				s.draw(time.Now()) // la boucle est suspendue pendant qu'on tire sur un bord
			}
			return 0
		case wmMouseMove:
			s.pointerMoved(int(int16(lparam)), int(int16(lparam>>16)))
			if !s.tracking {
				s.tracking = true
				tme := trackMouseEvent{flags: tmeLeave, hwnd: hwnd}
				tme.size = uint32(unsafe.Sizeof(tme))
				procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
			}
			return 0
		case wmMouseLeave:
			s.hasMouse, s.tracking = false, false
			return 0
		case wmMouseWheel:
			s.wheel(float64(int16(wparam>>16)) / 120)
			return 0
		case wmLButtonDown:
			if s.press(int(int16(lparam)), int(int16(lparam>>16))) {
				procSetCapture.Call(hwnd) // la glissière suit la souris même hors de la fenêtre
			}
			return 0
		case wmLButtonUp:
			if s.dragKey != "" { // fin du glisser : pas un clic
				s.dragKey = ""
				procReleaseCapture.Call()
				return 0
			}
			s.release(int(int16(lparam)), int(int16(lparam>>16)))
			return 0
		case wmCaptureChanged: // capture perdue (Alt+Tab, fenêtre système…) : on lâche
			s.dragKey = ""
			return 0
		}
	}
	r, _, _ := procDefWindowProc.Call(hwnd, msg, wparam, lparam)
	return r
}
