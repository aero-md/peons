package main

import (
	"image"
	"slices"
	"sync"
	"time"

	"peons/internal/proc"
	"peons/internal/session"
)

// Le menu du clic droit sur un clawd, dans l'allure de l'étiquette de survol (qui reste
// ouverte tant qu'il l'est) :
//   - « Terminer la session » : un premier clic demande confirmation (« Confirmer ? »), le
//     second tue Claude Code et ses descendants. Grisé quand le processus est inconnu ;
//   - « Chapeau ▸ » : un sous-menu, « Aucun » puis tous les chapeaux, sans aperçu (à
//     découvrir ; le menu reste lisible). Le chapeau porté est coché et grisé. Choisir ne
//     ferme pas le menu. Grisé pour un chef, dont le casque tient lieu de chapeau ;
//   - « Options » : les réglages, ce clawd choisi, comme un double-clic, mais sans risquer
//     de mettre son terminal au premier plan.
//
// Il se ferme quand la souris a quitté le menu, le sous-menu et le clawd depuis menuGrace,
// au clic sur l'île, ou quand le clawd s'en va. Le menu ne prend jamais le focus (le
// terminal le garde) : Échap ne lui parvient donc pas.

const (
	menuGrace = 150 * time.Millisecond // la souris peut s'écarter ce temps-là sans fermer le menu
	menuPoll  = 50 * time.Millisecond  // menu ouvert : on regarde où est la souris à cette cadence
)

// Les fenêtres du menu.
const (
	menuMain = 0 // le menu
	menuSub  = 1 // le sous-menu des chapeaux
)

// Les lignes du menu, par identifiant (menuItem.id) : leur place dépend de celles qui
// sont montrées (« Chapeau » n'y est que si les chapeaux sont actifs, hatsEnabled).
const (
	itemEnd      = iota + 1 // Terminer la session
	itemHat                 // Chapeau ▸
	itemSettings            // Options : les réglages, sans mettre le terminal au premier plan
)

// itemIndex : la place de la ligne id parmi items, -1 si elle n'y est pas.
func itemIndex(items []menuItem, id int) int {
	return slices.IndexFunc(items, func(it menuItem) bool { return it.id == id })
}

// menuWindow : une fenêtre de menu (menu_windows.go).
type menuWindow interface {
	// Show dessine le panneau et le place : place reçoit sa taille, en pixels d'écran, et
	// ses lignes (dans la fenêtre), et rend son coin haut-gauche. Show rend la fenêtre à
	// l'écran et les lignes.
	Show(p menuPanel, place func(size image.Point, rows []image.Rectangle) image.Point) (win image.Rectangle, rows []image.Rectangle)
	Hide()
	Destroy()
}

// menuItem : une ligne.
type menuItem struct {
	id       int // itemEnd… pour le menu ; le sous-menu n'en a pas besoin
	label    string
	checked  bool // coche devant
	disabled bool // grisé, sans effet au clic
	submenu  bool // une flèche : le sous-menu s'ouvre au survol
	danger   bool // en rouge (la confirmation)
}

// menuPanel : ce qu'une fenêtre de menu montre.
type menuPanel struct {
	items []menuItem
	hover int     // ligne survolée, -1 : aucune
	scale float64 // facteur, comme l'étiquette (tipScale)
}

// ctxMenu : le menu ouvert.
type ctxMenu struct {
	view     *view
	at       image.Point // le curseur au clic droit, en pixels d'écran
	confirm  bool        // « Terminer la session » attend sa confirmation
	hover    int         // ligne survolée du menu, -1 : aucune
	subHover int         // du sous-menu
	subOpen  bool
	wins     [2]image.Rectangle // les fenêtres à l'écran (vide : cachée)
	rows     [2][]image.Rectangle
	outSince time.Time // la souris est hors du menu et du clawd depuis cet instant ; zéro : dedans
}

// menuInput : la souris sur une fenêtre du menu, notée par sa procédure pour la boucle.
type menuInput struct {
	win   int
	click bool
	pt    image.Point // dans la fenêtre
}

var (
	menuMu    sync.Mutex
	menuQueue []menuInput
)

func pushMenuInput(in menuInput) {
	menuMu.Lock()
	menuQueue = append(menuQueue, in)
	menuMu.Unlock()
	wake()
}

func (a *app) drainMenuInput(now time.Time) {
	menuMu.Lock()
	queued := menuQueue
	menuQueue = nil
	menuMu.Unlock()
	for _, in := range queued {
		a.menuPointer(in, now)
	}
}

// openMenu : clic droit en (x, y) dans la fenêtre, (gx, gy) sur l'écran. Sur un clawd,
// son menu s'ouvre au curseur et son étiquette reste affichée ; ailleurs, rien.
// L'étiquette n'est jamais cachée en chemin : elle se met à jour sur place (cachée puis
// remontrée, elle clignotait).
func (a *app) openMenu(x, y, gx, gy float32, now time.Time) {
	v, ok := a.viewAt(x, y)
	if !ok { // à côté des clawd : un menu ouvert se ferme
		a.closeMenu()
		a.hideTip()
		return
	}
	a.hideMenu() // celui d'un autre clawd (ou du même) cède la place, l'étiquette reste
	a.menu = &ctxMenu{view: v, at: image.Pt(int(gx), int(gy)), hover: -1, subHover: -1}
	a.tipView = v
	a.refreshTip(now)
	a.showMenu()
}

// closeMenu ferme le menu et son étiquette (la souris revenue sur un clawd la refera paraître).
func (a *app) closeMenu() {
	if a.menu == nil {
		return
	}
	a.hideMenu()
	a.hideTip()
}

// hideMenu ferme le menu seul : l'étiquette reste.
func (a *app) hideMenu() {
	if a.menu == nil {
		return
	}
	a.menu = nil
	for _, w := range a.menuWin {
		if w != nil {
			w.Hide()
		}
	}
}

// mainItems : les lignes du menu.
func (a *app) mainItems() []menuItem {
	m := a.menu
	end := menuItem{id: itemEnd, label: "Terminer la session", disabled: !opt.demo && m.view.sess.PID == 0}
	if m.confirm {
		end.label, end.danger = "Confirmer ?", true
	}
	items := []menuItem{end}
	if hatsEnabled {
		hat := menuItem{id: itemHat, label: "Chapeau", submenu: true, disabled: a.equip == nil}
		if o := a.outfit(m.view.sess.ID); o.InTeam && o.Chief {
			hat.disabled = true // le casque du chef tient lieu de chapeau
		}
		items = append(items, hat)
	}
	return append(items, menuItem{id: itemSettings, label: "Options"})
}

// subItems : « Aucun », puis les chapeaux ; le porté est coché et grisé.
func (a *app) subItems() []menuItem {
	cur := a.hats[a.menu.view.sess.ID]
	if !a.knownHat(cur) {
		cur = ""
	}
	items := []menuItem{{label: "Aucun", checked: cur == "", disabled: cur == ""}}
	if a.equip != nil {
		for _, h := range a.equip.Hats() {
			on := h.ID == cur
			items = append(items, menuItem{label: h.Name, checked: on, disabled: on})
		}
	}
	return items
}

// showMenu dessine le menu (et le sous-menu s'il est ouvert) dans leurs fenêtres.
func (a *app) showMenu() {
	m := a.menu
	if m == nil {
		return
	}
	for i := range a.menuWin {
		if a.menuWin[i] == nil {
			a.menuWin[i] = newMenuWindow(i)
		}
	}
	scale := tipScale(a.tipSize, a.ov.DisplayScale())
	work := screenWork(m.at)
	m.wins[menuMain], m.rows[menuMain] = a.menuWin[menuMain].Show(menuPanel{items: a.mainItems(), hover: m.hover, scale: scale},
		func(size image.Point, _ []image.Rectangle) image.Point {
			// au curseur, vers le bas et la droite ; de l'autre côté s'il n'y a pas la place
			p := m.at
			if p.X+size.X > work.Max.X {
				p.X -= size.X
			}
			if p.Y+size.Y > work.Max.Y {
				p.Y -= size.Y
			}
			return p
		})
	hat := itemIndex(a.mainItems(), itemHat)
	if !m.subOpen || hat < 0 || hat >= len(m.rows[menuMain]) {
		a.menuWin[menuSub].Hide()
		m.wins[menuSub], m.rows[menuSub] = image.Rectangle{}, nil
		return
	}
	main, row := m.wins[menuMain], m.rows[menuMain][hat]
	m.wins[menuSub], m.rows[menuSub] = a.menuWin[menuSub].Show(menuPanel{items: a.subItems(), hover: m.subHover, scale: scale},
		func(size image.Point, rows []image.Rectangle) image.Point {
			// à droite du menu, sa première ligne en face de « Chapeau » ; à gauche s'il le faut
			p := image.Pt(main.Max.X, main.Min.Y+row.Min.Y)
			if len(rows) > 0 {
				p.Y -= rows[0].Min.Y
			}
			if p.X+size.X > work.Max.X {
				p.X = main.Min.X - size.X
			}
			p.Y = max(work.Min.Y, min(p.Y, work.Max.Y-size.Y))
			return p
		})
}

// rowAt : la ligne d'une fenêtre sous le point (dans la fenêtre), -1 : aucune.
func rowAt(rows []image.Rectangle, pt image.Point) int {
	return slices.IndexFunc(rows, func(r image.Rectangle) bool { return pt.In(r) })
}

// menuPointer : la souris bouge ou clique sur une fenêtre du menu.
func (a *app) menuPointer(in menuInput, now time.Time) {
	m := a.menu
	if m == nil || in.win < 0 || in.win > 1 {
		return
	}
	m.outSince = time.Time{}
	idx := rowAt(m.rows[in.win], in.pt)
	if in.win == menuMain {
		items := a.mainItems()
		a.hoverMain(idx, items)
		if in.click && idx >= 0 && !items[idx].disabled {
			switch items[idx].id {
			case itemEnd:
				if !m.confirm {
					m.confirm = true
				} else {
					v := m.view
					a.closeMenu()
					a.endSession(v)
					return
				}
			case itemHat:
				m.subOpen = true
			case itemSettings:
				a.selected = m.view.sess.ID
				a.closeMenu()
				a.openSettings()
				return
			}
		}
	} else {
		m.subHover = idx
		m.hover = itemIndex(a.mainItems(), itemHat)
		if in.click && idx >= 0 {
			items := a.subItems()
			if !items[idx].disabled {
				hat := ""
				if idx > 0 {
					hat = a.equip.Hats()[idx-1].ID
				}
				a.setHat(m.view.sess.ID, hat) // le menu reste ouvert : la coche passe sur le nouveau
			}
		}
	}
	a.showMenu()
}

// hoverMain : la ligne idx du menu est survolée ; « Chapeau » ouvre le sous-menu, une
// autre ligne le ferme. Quitter « Terminer » annule la confirmation.
func (a *app) hoverMain(idx int, items []menuItem) {
	m := a.menu
	m.hover = idx
	id := 0
	if idx >= 0 && idx < len(items) {
		id = items[idx].id
	}
	if id != itemEnd {
		m.confirm = false
	}
	switch {
	case id == itemHat && !items[idx].disabled:
		m.subOpen = true
	case idx >= 0:
		m.subOpen = false
	}
}

// tickMenu : menu ouvert, à chaque tour de boucle. Il se ferme si le clawd s'en va, ou si
// la souris a quitté le menu, le sous-menu et le clawd depuis menuGrace ; il perd le
// survol des lignes que la souris a quittées. Rend le prochain réveil.
func (a *app) tickMenu(now time.Time) time.Time {
	m := a.menu
	if m == nil {
		return time.Time{}
	}
	i := slices.Index(a.views, m.view)
	if i < 0 || !m.view.dying.IsZero() || !m.view.born.IsZero() || m.view.burst != nil {
		a.closeMenu()
		return time.Time{}
	}
	cur := cursorPos()
	inMain, inSub := cur.In(m.wins[menuMain]), m.subOpen && cur.In(m.wins[menuSub])
	changed := false
	if !inMain && !inSub && m.hover >= 0 && !(m.subOpen && m.hover == itemIndex(a.mainItems(), itemHat)) {
		m.hover, m.confirm, changed = -1, false, true
	}
	if !inSub && m.subHover >= 0 {
		m.subHover, changed = -1, true
	}
	if inMain || inSub || cur.In(a.viewBounds(i, m.view)) {
		m.outSince = time.Time{}
	} else if m.outSince.IsZero() {
		m.outSince = now
	} else if now.Sub(m.outSince) >= menuGrace {
		a.closeMenu()
		return time.Time{}
	}
	if changed {
		a.showMenu()
	}
	return now.Add(menuPoll)
}

// viewBounds : tout ce que dessine le bonhomme i (corps, chapeau, panneau…), en pixels
// d'écran.
func (a *app) viewBounds(i int, v *view) image.Rectangle {
	ox, oy := a.ov.Position()
	var r image.Rectangle
	for _, p := range a.layout(i, v) {
		b := p.img.Bounds()
		r = r.Union(image.Rect(p.at.X, p.at.Y, p.at.X+b.Dx()*a.ui, p.at.Y+b.Dy()*a.ui))
	}
	return r.Add(image.Pt(ox, oy))
}

// endSession termine la session du bonhomme : Claude Code et tout ce qu'il a lancé (son
// processus et ses descendants). Le bonhomme part aussitôt, sans attendre que Peons
// remarque le processus mort. En démo, il s'en va comme au clic du milieu.
func (a *app) endSession(v *view) {
	id, pid, started := v.sess.ID, v.sess.PID, v.sess.Started
	if opt.demo {
		a.post(session.Event{Session: id, Name: "SessionEnd"})
		return
	}
	if pid == 0 {
		return
	}
	go func() {
		if err := proc.KillTree(pid, started); err != nil {
			logf("terminer la session %s : %v", id, err)
			return
		}
		a.post(session.Event{Session: id, Name: "SessionEnd", Reason: "peons"})
	}()
}
