package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"

	"peons/internal/claudecfg"
	"peons/internal/mood"
	"peons/internal/session"
)

// La fenêtre de réglages : une vraie fenêtre Windows (settings_windows.go), ouverte
// à la demande (menu de l'icône ou double-clic sur un bonhomme) et détruite à la
// fermeture, donc elle ne coûte rien tant qu'elle est fermée. Tout est dessiné par
// Go dans une section DIB que Windows recopie à l'écran : ni DLL ni GPU.
//
// Elle est en pixel art, comme les clawd : une herbe rase en fond (backdrop.go), des
// panneaux sombres translucides devant, la police PxPlus IBM EGA 8x14 des étiquettes,
// et des glissières dont la poignée est un petit clawd. Toutes les mesures sont en
// pixels d'art, chacun s.k pixels d'écran (l'échelle de l'écran arrondie à l'entier) :
// police, clawd et herbe restent nets.

const (
	setW      = 480 // largeur de la fenêtre, en pixels d'art
	setM      = 24  // marge du contenu
	setPanel  = 12  // marge des panneaux : un peu plus près du bord que leur contenu
	wheelStep = 48  // pixels d'art défilés par cran de molette
	fontPx    = 16  // corps de la police auquel un pixel de police vaut un pixel d'art
)

var (
	// les couleurs du thème choisi (theme.go : voir theme pour leur rôle), posées par useTheme
	colInk, colPanel, colRim, colRule, colWell     color.NRGBA
	colText, colMuted, colFaint, colAccent         color.NRGBA
	colButton, colButtonHi, colRowSel, colRowHover color.NRGBA
	colTrack, colThumb, colDim, colPlain           color.NRGBA

	// les mêmes dans tous les thèmes
	colClawd   = color.NRGBA{0xf1, 0x79, 0x44, 0xff}
	colGrass   = color.NRGBA{0x83, 0xb9, 0x41, 0xff} // l'herbe de l'île : glissière remplie, case cochée
	colGrassHi = color.NRGBA{0xa6, 0xd3, 0x5c, 0xff}
	colGrassLo = color.NRGBA{0x55, 0x91, 0x27, 0xff}

	// la croix de fermeture, comme celle de Windows : rouge au survol
	colCloseHi = color.NRGBA{0xe8, 0x11, 0x23, 0xff}

	// les états des sessions
	colGreen   = color.NRGBA{0x86, 0xef, 0xac, 0xff}
	colAmber   = color.NRGBA{0xfb, 0xbf, 0x24, 0xff}
	colWorking = color.NRGBA{0x60, 0xa5, 0xfa, 0xff}
	colSad     = color.NRGBA{0xa7, 0x8b, 0xfa, 0xff}
	colCompact = color.NRGBA{0xf4, 0x72, 0xb6, 0xff}
	colAsleep  = color.NRGBA{0x64, 0x74, 0x8b, 0xff}
)

type textStyle uint8

const (
	styleBody textStyle = iota
	styleSmall
	styleBold
	styleTitle
	nStyles
)

// styleSize : le corps de chaque style, en multiples de fontPx (la police n'est nette
// qu'à ces tailles-là ; « small » ne se distingue donc que par sa couleur).
// styleBoldFace : la police n'a pas de gras, il est simulé en doublant le texte un
// pixel d'art plus à droite.
var (
	styleSize     = [nStyles]int{1, 1, 1, 2}
	styleBoldFace = [nStyles]bool{false, false, true, false}
)

type opKind uint8

const (
	opFill  opKind = iota // rectangle plein (fondu si la couleur est translucide)
	opFrame               // contour d'un pixel d'art
	opNotch               // contour d'un pixel d'art sans les coins
	opText
	opPanel    // panneau : fond translucide, reflet, contour sans les coins
	opPic      // une image de s.pics, coin haut-gauche en r.Min
	opBackdrop // l'herbe du fond sur r : l'en-tête cache ce qui défile dessous
)

// op est une instruction de dessin ; la liste d'instructions d'une image sert
// aussi à savoir si quelque chose a changé depuis la précédente (comparable).
type op struct {
	kind  opKind
	r     image.Rectangle // pour opText et opPic : seul Min compte (coin haut-gauche)
	col   color.NRGBA
	text  string
	style textStyle
	pic   uint8
	fixed bool // en coordonnées de la fenêtre : ne défile pas (l'en-tête, le cadre)
}

// les images de s.pics
const (
	picClawd    = iota // poignée des glissières
	picClawdOff        // la même, grisée
	nPics
)

type hit struct {
	r   image.Rectangle
	act func()
}

// sliderHit : une glissière de la dernière image, pour la saisir et la faire glisser.
type sliderHit struct {
	key    string
	r      image.Rectangle // où la saisir, en coordonnées du contenu
	lo, hi int             // abscisses du centre de la poignée à la première et à la dernière position
	n, at  int             // nombre de positions, position courante
	set    func(int)
}

// pos : la position la plus proche de l'abscisse x.
func (sl sliderHit) pos(x int) int {
	if sl.n <= 1 || sl.hi <= sl.lo {
		return 0
	}
	t := float64(x-sl.lo) / float64(sl.hi-sl.lo)
	return max(0, min(sl.n-1, int(math.Round(t*float64(sl.n-1)))))
}

type settings struct {
	a     *app
	hwnd  uintptr
	icon  uintptr
	scale float64 // échelle de l'écran (96 ppp = 1), pour les dimensions de la fenêtre
	k     int     // pixels d'écran par pixel d'art des réglages
	faces [nStyles]font.Face
	W, H  int // taille de la zone cliente, en pixels

	// canvas est la mémoire de la section DIB (BGRA) lue comme une image RGBA :
	// rouge et bleu y sont échangés, d'où bgr à chaque couleur écrite. pics et
	// backdrop y sont déjà convertis (toCanvas).
	dib      dibSection
	canvas   *image.RGBA
	pics     [nPics]*image.RGBA
	backdrop *image.RGBA // carreau d'herbe de l'île floue (lawnBackdrop), répété sur tout le fond ; nil : colLawn

	contentH   int // hauteur du contenu au dernier build (peut dépasser H → défilement)
	scroll     int // décalage de défilement vertical, en pixels (0 : haut)
	prevScroll int // scroll du dernier rendu, pour savoir s'il faut redessiner

	ops      []op
	prev     []op
	hits     []hit
	sliders  []sliderHit
	dragKey  string // la glissière tenue par la souris, "" sinon
	mouse    image.Point
	hasMouse bool
	tracking bool // Windows a été prié de signaler la sortie de la souris

	legacyHook string  // ancien hook de peons trouvé dans settings.json, ou ""
	info       infoTip // la bulle de la pastille « i » survolée, refaite à chaque build
	lastInfo   infoTip // celle du build d'avant : son survol la garde ouverte

	edit textEdit // la saisie au clavier en cours (un seul champ à la fois)

	dropKey string   // la liste déroulante ouverte (voir selectBox), "" : aucune
	drop    dropList // la liste ouverte telle que le dernier build l'a posée
}

// dropList : une liste déroulante ouverte, ses options sous sa case.
type dropList struct {
	key     string
	box     image.Rectangle // la case fermée, en coordonnées du contenu
	list    image.Rectangle // les options déroulées dessous (drawDrop)
	options []string
	at      int
	set     func(int)
}

// textEdit : un champ en cours de saisie. Le caret est toujours au bout du texte.
type textEdit struct {
	key    string // le champ (voir field) ; "" : aucune saisie
	text   string
	fresh  bool                   // la première frappe remplace le texte (il est « sélectionné »)
	bad    bool                   // la dernière validation a été refusée
	digits int                    // > 0 : un nombre, de ce nombre de chiffres au plus, groupés par trois à l'affichage
	box    image.Rectangle        // le champ dessiné, en coordonnées du contenu (refait à chaque build)
	commit func(text string) bool // applique le texte ; faux : refusé, la saisie continue
}

// maxEditLen : la longueur maximale d'une saisie, en caractères.
const maxEditLen = 48

// beginEdit ouvre la saisie du champ key, avec text pour départ. fresh : la première
// frappe le remplace.
func (s *settings) beginEdit(key, text string, fresh bool, commit func(string) bool) {
	s.edit = textEdit{key: key, text: text, fresh: fresh, commit: commit}
}

// cancelEdit ferme la saisie sans rien appliquer.
func (s *settings) cancelEdit() { s.edit = textEdit{} }

// commitEdit applique la saisie : fermée si le texte est accepté, gardée ouverte
// (et signalée) sinon. Dit si elle a été acceptée.
func (s *settings) commitEdit() bool {
	e := s.edit
	if e.key == "" {
		return true
	}
	s.edit = textEdit{}
	if e.commit != nil && !e.commit(strings.TrimSpace(e.text)) {
		if s.edit.key == "" { // commit n'a pas ouvert d'autre saisie : on garde celle-ci
			e.bad, e.fresh = true, false
			s.edit = e
		}
		return false
	}
	return true
}

// typeChar reçoit un caractère tapé (WM_CHAR) : Entrée valide, Retour arrière efface.
func (s *settings) typeChar(c rune) {
	if s.edit.key == "" {
		return
	}
	switch {
	case c == '\r':
		s.commitEdit()
		return
	case c == '\b':
		if s.edit.fresh {
			s.edit.text = ""
		} else if r := []rune(s.edit.text); len(r) > 0 {
			s.edit.text = string(r[:len(r)-1])
		}
	case c < ' ' || c == 0x7f || c >= 0xd800 && c < 0xe000: // contrôles, moitiés de surrogates
		return
	case s.edit.digits > 0 && (c < '0' || c > '9'): // un nombre : rien que des chiffres
		return
	default:
		if s.edit.fresh {
			s.edit.text = ""
		}
		limit := maxEditLen
		if s.edit.digits > 0 {
			limit = s.edit.digits
		}
		if len([]rune(s.edit.text)) < limit {
			s.edit.text += string(c)
		}
	}
	s.edit.fresh, s.edit.bad = false, false
}

// digitGap : l'écart entre deux groupes de trois chiffres d'un nombre saisi, en pixels
// d'art (un demi-caractère). Il n'est que dessiné : le texte n'a pas d'espace.
const digitGap = 4

// digitGroups coupe une suite de chiffres en groupes de trois, depuis la droite :
// « 1000000 » → « 1 », « 000 », « 000 ».
func digitGroups(s string) []string {
	var out []string
	for head := len(s) % 3; s != ""; head = 3 {
		if head == 0 {
			head = 3
		}
		out, s = append(out, s[:head]), s[head:]
	}
	return out
}

// field dessine le champ de saisie en cours dans r : un creux au cadre orangé (ambre si
// la dernière validation a été refusée), le texte et le caret ; un texte trop long
// montre sa fin, un nombre a ses chiffres groupés par trois. Un clic dans le champ ne
// va pas à ce qu'il couvre.
func (s *settings) field(r image.Rectangle) {
	s.edit.box = r
	edge := colAccent
	if s.edit.bad {
		edge = colAmber
	}
	s.fillRect(r, colWell)
	s.frameRect(r, edge)
	pad := s.p(4)
	caretW := s.k
	room := r.Dx() - 2*pad - caretW - s.k
	parts := []string{s.edit.text}
	if s.edit.digits > 0 {
		parts = digitGroups(s.edit.text)
	} else {
		for parts[0] != "" && s.measure(parts[0], styleBody) > room {
			_, n := utf8.DecodeRuneInString(parts[0])
			parts[0] = parts[0][n:]
		}
	}
	width := 0
	for i, p := range parts {
		if i > 0 {
			width += s.p(digitGap)
		}
		width += s.measure(p, styleBody)
	}
	cell := s.lineH(styleBody) - s.p(2)
	ty := r.Min.Y + (r.Dy()-cell)/2
	x := r.Min.X + pad
	if s.edit.fresh && width > 0 { // « sélectionné » : sur fond orangé, comme une sélection
		s.fillRect(image.Rect(x-s.k, ty, x+width+s.k, ty+cell), colRule)
	}
	for i, p := range parts {
		if i > 0 {
			x += s.p(digitGap)
		}
		x += s.text(x, ty, p, styleBody, colText)
	}
	cx := x + s.k
	s.fillRect(image.Rect(cx, ty+s.p(1), cx+caretW, ty+cell-s.p(1)), colText)
	s.onClick(r, func() {})
}

// pixelUnit : pixels d'écran par pixel d'art des réglages, l'échelle de l'écran
// arrondie à l'entier (au moins 1).
func pixelUnit(scale float64) int { return max(1, int(math.Round(scale))) }

// p : v pixels d'art, en pixels d'écran.
func (s *settings) p(v int) int { return v * s.k }

const legacyHookNotice = "Des hooks de peons sont encore dans le settings.json de Claude Code : le plugin les remplace, chaque événement serait reçu deux fois. Retire-les de ~/.claude/settings.json (entrées dont la commande finit par « peons.exe hook »)."

// legacyHook donne la commande d'un ancien hook de peons dans settings.json, ou "".
func legacyHook() string {
	dir, err := claudecfg.Dir()
	if err != nil {
		return ""
	}
	return claudecfg.LegacyCommand(dir)
}

// refreshHook relit les réglages de Claude Code à la recherche d'anciens hooks.
func (s *settings) refreshHook() { s.legacyHook = legacyHook() }

// pointerMoved note la position de la souris dans la fenêtre (survol), et fait
// suivre la glissière tenue.
func (s *settings) pointerMoved(x, y int) {
	s.mouse, s.hasMouse = image.Pt(x, y), true
	if s.dragKey != "" {
		s.dragTo(x)
	}
}

// wheel fait défiler le contenu : notches > 0, molette vers le haut, remonte.
func (s *settings) wheel(notches float64) {
	s.scroll -= int(notches * float64(s.p(wheelStep))) // clampé au rendu
}

// press traite l'appui du bouton gauche en (x, y) de la fenêtre : sur une glissière,
// elle saute à cette position et la souris la tient jusqu'au relâchement. Dit si une
// glissière a été saisie.
func (s *settings) press(x, y int) bool {
	pt := image.Pt(x, y+s.scroll)
	if y < s.headerH() || pt.In(s.info.box) || s.dropKey != "" { // l'en-tête, la bulle et la liste ouvertes couvrent ce qui est dessous
		return false
	}
	for _, sl := range s.sliders {
		if sl.set != nil && pt.In(sl.r) {
			s.dragKey = sl.key
			s.dragTo(x)
			return true
		}
	}
	return false
}

// dragTo met la glissière tenue à la position la plus proche de x.
func (s *settings) dragTo(x int) {
	for _, sl := range s.sliders {
		if sl.key == s.dragKey && sl.set != nil {
			if i := sl.pos(x); i != sl.at {
				sl.set(i)
			}
			return
		}
	}
}

// release traite le relâchement du bouton gauche en (x, y) de la fenêtre.
func (s *settings) release(x, y int) {
	if y < s.headerH() { // l'en-tête : seule la croix répond (le reste déplace la fenêtre)
		if image.Pt(x, y).In(s.closeRect()) {
			pendingActions.Or(actCloseSettings)
			wake()
		}
		return
	}
	pt := image.Pt(x, y+s.scroll)               // coordonnées du contenu (défilement inclus)
	if s.edit.key != "" && !pt.In(s.edit.box) { // un clic ailleurs valide la saisie, ou l'abandonne si elle est refusée
		if !s.commitEdit() {
			s.cancelEdit()
		}
	}
	if s.dropKey != "" && !pt.In(s.drop.box) && !pt.In(s.drop.list) { // un clic hors de la liste ouverte la referme, sans plus
		s.dropKey = ""
		return
	}
	for i := len(s.hits) - 1; i >= 0; i-- {
		if pt.In(s.hits[i].r) {
			s.hits[i].act()
			break
		}
	}
}

// ensureCanvas (re)crée l'image de la fenêtre quand sa taille change.
func (s *settings) ensureCanvas() {
	if s.canvas != nil && s.dib.w == s.W && s.dib.h == s.H {
		return
	}
	s.dib.create(s.W, s.H)
	s.canvas = &image.RGBA{Pix: s.dib.bits, Stride: 4 * s.W, Rect: image.Rect(0, 0, s.W, s.H)}
	s.prev = nil // tout est à redessiner
}

// draw construit l'image puis, si elle a changé (contenu ou défilement), la dessine
// décalée du scroll courant. Le contenu peut dépasser la fenêtre : il défile devant
// l'herbe, qui ne bouge pas.
func (s *settings) draw(now time.Time) {
	s.contentH = s.build(now)
	maxScroll := max(0, s.contentH-s.H)
	s.scroll = max(0, min(s.scroll, maxScroll))
	if s.W <= 0 || s.H <= 0 { // réduite dans la barre des tâches
		return
	}
	s.ensureCanvas()
	if slices.Equal(s.ops, s.prev) && s.scroll == s.prevScroll {
		return
	}
	s.prev = append(s.prev[:0], s.ops...)
	s.prevScroll = s.scroll
	s.paint(maxScroll)
	s.present()
}

// paint dessine dans le canevas les instructions du dernier build, décalées du scroll.
func (s *settings) paint(maxScroll int) {
	s.paintBackdrop()
	scrolled := true
	for _, o := range s.ops {
		r := o.r
		if !o.fixed {
			r = r.Sub(image.Pt(0, s.scroll))
			if r.Min.Y > s.H || r.Max.Y < -s.p(40) { // entièrement hors de la vue
				continue
			}
		} else if scrolled { // fin du contenu : le fondu, la barre de défilement, puis l'en-tête par-dessus
			s.paintFade()
			s.scrollbar(maxScroll)
			scrolled = false
		}
		switch o.kind {
		case opBackdrop:
			s.paintBackdropIn(r, 0xff)
		case opFill:
			s.paintRect(r, o.col)
		case opFrame:
			s.paintFrame(r, o.col)
		case opNotch:
			s.paintNotch(r, o.col)
		case opText:
			s.paintText(r.Min.X, r.Min.Y, o.text, o.style, o.col)
		case opPanel:
			s.paintPanel(r)
		case opPic:
			if pic := s.pics[o.pic]; pic != nil {
				draw.Draw(s.canvas, pic.Rect.Sub(pic.Rect.Min).Add(r.Min), pic, pic.Rect.Min, draw.Over)
			}
		}
	}
	if scrolled {
		s.paintFade()
		s.scrollbar(maxScroll)
	}
}

// paintBackdrop couvre la fenêtre du fond du thème.
func (s *settings) paintBackdrop() { s.paintBackdropIn(s.canvas.Rect, 0xff) }

// paintBackdropIn : le fond sur r seulement (l'en-tête, qui cache ce qui défile dessous ;
// le fondu sous lui), d'opacité alpha, voile du thème compris. Le carreau reste calé sur
// le coin de la fenêtre : l'en-tête et le fondu se raccordent au reste.
func (s *settings) paintBackdropIn(r image.Rectangle, alpha uint8) {
	r = r.Intersect(s.canvas.Rect)
	if r.Empty() || alpha == 0 {
		return
	}
	s.paintTile(r, alpha)
	if colDim.A > 0 {
		veil := colDim
		veil.A = uint8(int(veil.A) * int(alpha) / 0xff)
		draw.Draw(s.canvas, r, &image.Uniform{bgr(veil)}, image.Point{}, draw.Over)
	}
}

// paintTile : le carreau du fond (ou sa couleur unie) répété sur r, d'opacité alpha.
func (s *settings) paintTile(r image.Rectangle, alpha uint8) {
	var mask image.Image // nil : opaque
	mode := draw.Src
	if alpha < 0xff {
		mask, mode = &image.Uniform{color.Alpha{alpha}}, draw.Over
	}
	t := s.backdrop
	if t == nil {
		draw.DrawMask(s.canvas, r, &image.Uniform{bgr(colPlain)}, image.Point{}, mask, image.Point{}, mode)
		return
	}
	tw, th := t.Rect.Dx(), t.Rect.Dy()
	for y := r.Min.Y / th * th; y < r.Max.Y; y += th {
		for x := r.Min.X / tw * tw; x < r.Max.X; x += tw {
			tile := image.Rect(x, y, x+tw, y+th)
			part := tile.Intersect(r)
			draw.DrawMask(s.canvas, part, t, t.Rect.Min.Add(part.Min.Sub(tile.Min)), mask, image.Point{}, mode)
		}
	}
}

// fadeH : la hauteur du fondu sous l'en-tête, en pixels d'art.
const fadeH = 24

// fadeAlpha : l'opacité du fond posé sur la rangée i (0 : contre l'en-tête) du fondu,
// défilé de scroll pixels. Le contenu y réapparaît en ease-out, 1 − (1 − t)² : vite
// contre l'en-tête, puis de plus en plus doucement, sans arête au bas du fondu. Le
// fondu monte avec le défilement : tout en haut, rien n'est coupé, rien ne s'efface.
func (s *settings) fadeAlpha(i, scroll int) uint8 {
	if scroll <= 0 || i < 0 || i >= fadeH {
		return 0
	}
	t := (float64(i) + 0.5) / fadeH
	hide := (1 - t) * (1 - t) * min(1, float64(scroll)/float64(s.p(fadeH)))
	return uint8(math.Round(hide * 0xff))
}

// paintFade efface le contenu qui passe juste sous l'en-tête, rangée de pixels d'art par
// rangée (le fondu reste en marches nettes) : au lieu d'être tranché net, il se fond dans
// l'herbe.
func (s *settings) paintFade() {
	top := s.headerH()
	for i := range fadeH {
		y := top + s.p(i)
		s.paintBackdropIn(image.Rect(0, y, s.W, y+s.k), s.fadeAlpha(i, s.scroll))
	}
}

// scrollbar dessine l'indicateur de défilement sur le bord droit quand le contenu
// dépasse la fenêtre.
func (s *settings) scrollbar(maxScroll int) {
	if maxScroll <= 0 || s.contentH <= 0 {
		return
	}
	bw, x0, top := s.p(4), s.W-s.p(6), s.headerH() // sous l'en-tête
	view := s.H - top
	thumbH := max(s.p(24), view*s.H/s.contentH)
	ty := top + (view-thumbH)*s.scroll/maxScroll
	s.paintRect(image.Rect(x0, top, x0+bw, s.H), colTrack)
	thumb := image.Rect(x0, ty, x0+bw, ty+thumbH)
	s.paintRect(thumb, colThumb)
	s.paintFrame(thumb, colInk) // détouré : clair, il se perdrait dans l'herbe
}

// bgr : la couleur telle qu'elle s'écrit dans le canevas, prémultipliée, rouge et bleu
// échangés.
func bgr(c color.NRGBA) color.RGBA {
	m := func(v uint8) uint8 { return uint8(uint16(v) * uint16(c.A) / 255) }
	return color.RGBA{R: m(c.B), G: m(c.G), B: m(c.R), A: c.A}
}

func (s *settings) paintRect(r image.Rectangle, c color.NRGBA) {
	mode := draw.Over
	if c.A == 0xff {
		mode = draw.Src
	}
	draw.Draw(s.canvas, r, &image.Uniform{bgr(c)}, image.Point{}, mode)
}

// paintFrame trace le contour d'un pixel d'art, à l'intérieur de r.
func (s *settings) paintFrame(r image.Rectangle, c color.NRGBA) {
	k := s.k
	s.paintRect(image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+k), c)
	s.paintRect(image.Rect(r.Min.X, r.Max.Y-k, r.Max.X, r.Max.Y), c)
	s.paintRect(image.Rect(r.Min.X, r.Min.Y+k, r.Min.X+k, r.Max.Y-k), c)
	s.paintRect(image.Rect(r.Max.X-k, r.Min.Y+k, r.Max.X, r.Max.Y-k), c)
}

// paintNotch : comme paintFrame, sans les quatre coins (l'angle arrondi du pixel art).
func (s *settings) paintNotch(r image.Rectangle, c color.NRGBA) {
	k := s.k
	s.paintRect(image.Rect(r.Min.X+k, r.Min.Y, r.Max.X-k, r.Min.Y+k), c)
	s.paintRect(image.Rect(r.Min.X+k, r.Max.Y-k, r.Max.X-k, r.Max.Y), c)
	s.paintRect(image.Rect(r.Min.X, r.Min.Y+k, r.Min.X+k, r.Max.Y-k), c)
	s.paintRect(image.Rect(r.Max.X-k, r.Min.Y+k, r.Max.X, r.Max.Y-k), c)
}

// paintPanel : un panneau devant la terre, sombre et translucide.
func (s *settings) paintPanel(r image.Rectangle) {
	in := r.Inset(s.k)
	s.paintRect(in, colPanel)
	s.paintRect(image.Rect(in.Min.X, in.Min.Y, in.Max.X, in.Min.Y+s.k), colRim)
	s.paintNotch(r, colInk)
}

// paintText dessine un texte dont le coin haut-gauche (de la cellule de la police)
// est en (x, y).
func (s *settings) paintText(x, y int, text string, st textStyle, c color.NRGBA) {
	face := s.faces[st]
	d := &font.Drawer{Dst: s.canvas, Src: &image.Uniform{bgr(c)}, Face: face, Dot: fixed.P(x, y+face.Metrics().Ascent.Ceil())}
	d.DrawString(text)
	if styleBoldFace[st] {
		d.Dot = fixed.P(x+s.k, y+face.Metrics().Ascent.Ceil())
		d.DrawString(text)
	}
}

func (s *settings) measure(text string, st textStyle) int {
	w := font.MeasureString(s.faces[st], text).Ceil()
	if styleBoldFace[st] && w > 0 {
		w += s.k
	}
	return w
}

// lineH : hauteur d'une ligne de texte du style (la cellule de la police et un
// interligne d'un pixel de police de chaque côté).
func (s *settings) lineH(st textStyle) int {
	m := s.faces[st].Metrics()
	return (m.Ascent + m.Descent).Ceil() + s.p(2*styleSize[st])
}

func (s *settings) fillRect(r image.Rectangle, c color.NRGBA) {
	s.ops = append(s.ops, op{kind: opFill, r: r, col: c})
}

func (s *settings) frameRect(r image.Rectangle, c color.NRGBA) {
	s.ops = append(s.ops, op{kind: opFrame, r: r, col: c})
}

func (s *settings) notchRect(r image.Rectangle, c color.NRGBA) {
	s.ops = append(s.ops, op{kind: opNotch, r: r, col: c})
}

func (s *settings) pic(at image.Point, id uint8) {
	s.ops = append(s.ops, op{kind: opPic, r: image.Rectangle{Min: at, Max: at}, pic: id})
}

// text pose un texte dont le coin haut-gauche est en (x, y) et rend sa largeur.
func (s *settings) text(x, y int, str string, st textStyle, c color.NRGBA) int {
	if str == "" {
		return 0
	}
	s.ops = append(s.ops, op{kind: opText, r: image.Rect(x, y, x, y), col: c, text: str, style: st})
	return s.measure(str, st)
}

// textRight : comme text, aligné à droite sur xr.
func (s *settings) textRight(xr, y int, str string, st textStyle, c color.NRGBA) {
	s.text(xr-s.measure(str, st), y, str, st, c)
}

// fit raccourcit str, avec « … », pour qu'il tienne en w pixels.
func (s *settings) fit(str string, st textStyle, w int) string {
	if s.measure(str, st) <= w {
		return str
	}
	r := []rune(str)
	for len(r) > 0 && s.measure(string(r)+"…", st) > w {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

// hint : un texte d'aide coupé à la largeur du contenu ; rend sa hauteur.
func (s *settings) hint(y int, str string, c color.NRGBA) int {
	x0, w := s.p(setM), s.p(setW-2*setM)
	h := 0
	for _, line := range wrap(str, func(l string) bool { return s.measure(l, styleSmall) <= w }) {
		s.text(x0, y+h, line, styleSmall, c)
		h += s.lineH(styleSmall)
	}
	return h
}

// hovered : r est en coordonnées du contenu, la souris en coordonnées fenêtre ; on
// ajoute le défilement pour les comparer.
func (s *settings) hovered(r image.Rectangle) bool {
	return s.hasMouse && s.mouse.Y >= s.headerH() && s.mouse.Add(image.Pt(0, s.scroll)).In(r)
}

func (s *settings) onClick(r image.Rectangle, act func()) { s.hits = append(s.hits, hit{r, act}) }

// marges intérieures des panneaux, en haut et en bas, en pixels d'art
const (
	panelTop    = 10
	panelBottom = 6
)

// beginPanel ouvre un panneau en y : rend l'instruction à compléter par endPanel
// (sa hauteur n'est connue qu'à la fin) et le haut de son contenu.
func (s *settings) beginPanel(y int) (panel, top int) {
	s.ops = append(s.ops, op{kind: opPanel, r: image.Rect(s.p(setPanel), y, s.p(setW-setPanel), y)})
	return len(s.ops) - 1, y + s.p(panelTop)
}

// endPanel ferme le panneau sous son contenu (qui finit en y) et rend où commence
// la suite.
func (s *settings) endPanel(panel, y int) int {
	s.ops[panel].r.Max.Y = y + s.p(panelBottom)
	return s.ops[panel].r.Max.Y + s.p(10)
}

// button : un bouton en relief, texte centré.
func (s *settings) button(r image.Rectangle, text string, act func()) {
	bg := colButton
	if s.hovered(r) {
		bg = colButtonHi
	}
	in := r.Inset(s.k)
	s.fillRect(in, bg)
	s.fillRect(image.Rect(in.Min.X, in.Min.Y, in.Max.X, in.Min.Y+s.k), colRim)
	s.notchRect(r, colInk)
	cell := s.lineH(styleBody) - s.p(2)
	s.text(r.Min.X+(r.Dx()-s.measure(text, styleBody))/2, r.Min.Y+(r.Dy()-cell)/2, text, styleBody, colText)
	s.onClick(r, act)
}

// section : titre en capitales orangées et filet.
func (s *settings) section(y int, title string) int {
	x0, xr := s.p(setM), s.p(setW-setM)
	s.text(x0, y, s.fit(strings.ToUpper(title), styleBody, xr-x0), styleBody, colAccent)
	return s.sectionRule(y)
}

// sectionRule trace le filet sous le titre posé en y et rend où commence le contenu.
func (s *settings) sectionRule(y int) int {
	x0, xr := s.p(setM), s.p(setW-setM)
	ly := y + s.lineH(styleBody) + s.p(1)
	s.fillRect(image.Rect(x0, ly, xr, ly+s.k), colRule)
	return ly + s.k + s.p(8)
}

// foldBox : le côté du bouton − / + d'une section repliable, en pixels d'art.
const foldBox = 18

// foldSection : comme section, en tête de panneau (y = haut de son contenu), avec
// en haut à droite un bouton − qui replie le panneau à son titre, + qui le déplie.
// Le bouton est centré dans la zone du titre, entre le bord haut du panneau et le
// filet. Replié, il ne reste que cette zone : le bord bas du panneau passe là où
// était le filet, si bien que titre et bouton ne bougent pas quand on bascule. Rend
// le haut du contenu, ou replié, le y à donner à endPanel.
func (s *settings) foldSection(y int, title string, folded bool, toggle func()) int {
	x0, xr := s.p(setM), s.p(setW-setM)
	zoneTop := y - s.p(panelTop) + s.k       // sous le bord haut du panneau
	ruleY := y + s.lineH(styleBody) + s.p(1) // le filet (voir sectionRule)
	bs := s.p(foldBox)
	by := zoneTop + (ruleY-zoneTop-bs)/2
	br := image.Rect(xr-bs, by, xr, by+bs)
	label := "−"
	if folded {
		label = "+"
	}
	s.button(br, label, toggle)
	s.text(x0, y, s.fit(strings.ToUpper(title), styleBody, br.Min.X-s.p(8)-x0), styleBody, colAccent)
	if folded {
		return ruleY + s.k - s.p(panelBottom) // endPanel pose le bord bas sur la ligne du filet
	}
	return s.sectionRule(y)
}

// checkbox : case à cocher et son libellé ; un clic n'importe où sur la ligne la bascule.
// toggle nil : grisée, ne répond pas. Rend la hauteur de la ligne.
func (s *settings) checkbox(y int, label string, on bool, toggle func()) int {
	return s.checkboxInfo(y, label, "", on, toggle)
}

// infoGlyph : la pastille « i » qui suit le libellé d'une option expliquée, en pixels
// d'art : un rond plein, le i en creux.
var infoGlyph = []string{
	"..#####..",
	".#######.",
	"####.####",
	"#########",
	"###..####",
	"####.####",
	"####.####",
	".###.###.",
	"..#####..",
}

// checkboxInfo : checkbox, et quand info n'est pas vide, une pastille « i » juste après
// le libellé ; survoler le libellé ou la pastille montre info dans une bulle sous la
// ligne (drawInfo), même grisée.
func (s *settings) checkboxInfo(y int, label, info string, on bool, toggle func()) int {
	x0, xr := s.p(setM), s.p(setW-setM)
	rowH, cb := s.p(20), s.p(12)
	cr := image.Rect(x0, y, xr, y+rowH)
	box := image.Rect(x0, y+(rowH-cb)/2, x0+cb, y+(rowH-cb)/2+cb)
	enabled := toggle != nil
	edge, text := colRule, colText
	switch {
	case !enabled:
		edge, text = colFaint, colFaint
	case s.hovered(cr):
		edge = colMuted
	}
	s.fillRect(box, colWell)
	s.frameRect(box, edge)
	if on { // une motte d'herbe ; grisée, de la terre
		in := box.Inset(s.p(3))
		hi, mid, lo := colGrassHi, colGrass, colGrassLo
		if !enabled {
			hi, mid, lo = colFaint, colFaint, colFaint
		}
		s.fillRect(in, mid)
		s.fillRect(image.Rect(in.Min.X, in.Min.Y, in.Max.X, in.Min.Y+s.k), hi)
		s.fillRect(image.Rect(in.Min.X, in.Max.Y-s.k, in.Max.X, in.Max.Y), lo)
	}
	cell := s.lineH(styleBody) - s.p(2)
	lx := x0 + cb + s.p(8)
	lw := s.text(lx, y+(rowH-cell)/2, label, styleBody, text)
	s.infoMark(image.Rect(lx, y, lx+lw, y+rowH), y+(rowH-cell)/2, info)
	if enabled {
		s.onClick(cr, toggle)
	}
	return rowH + s.p(6)
}

// infoMark : la pastille « i » juste après un libellé quand info n'est pas vide. label : sa
// ligne, du début du texte à sa fin ; ty : le haut du texte (posé par s.text). La pastille
// est centrée sur les capitales du libellé. Libellé, pastille et bulle forment une seule
// zone de survol, sans trou : la bulle s'ouvre au survol du libellé ou de la pastille,
// colle à la ligne et reste ouverte tant que la souris est dessus (drawInfo).
func (s *settings) infoMark(label image.Rectangle, ty int, info string) {
	if info == "" {
		return
	}
	gs := len(infoGlyph)
	caps, _ := font.BoundString(s.faces[styleBody], "H") // les capitales, autour de la ligne de base
	mid := ty + s.faces[styleBody].Metrics().Ascent.Ceil() + (caps.Min.Y+caps.Max.Y).Round()/2
	gx, gy := label.Max.X+s.p(6), mid-s.p(gs)/2
	zone := image.Rect(label.Min.X, label.Min.Y, gx+s.p(gs)+s.p(2), label.Max.Y)
	col := colMuted
	if s.hovered(zone) || s.lastInfo.text == info && s.hovered(s.lastInfo.box) {
		col = colText
		s.info = infoTip{text: info, zone: zone}
	}
	s.glyph(gx, gy, infoGlyph, col)
}

// glyph dessine un petit dessin en pixels d'art (« # » : plein), coin haut-gauche en (x, y).
func (s *settings) glyph(x, y int, rows []string, col color.NRGBA) {
	for py, line := range rows {
		for px := 0; px < len(line); { // une rangée : ses suites de pixels pleins
			if line[px] != '#' {
				px++
				continue
			}
			end := px
			for end < len(line) && line[end] == '#' {
				end++
			}
			s.fillRect(image.Rect(x+s.p(px), y+s.p(py), x+s.p(end), y+s.p(py+1)), col)
			px = end
		}
	}
}

// selectW : la largeur de la case d'une liste déroulante, en pixels d'art.
const selectW = 96

// la flèche d'une liste déroulante : vers le bas fermée, vers le haut ouverte
var (
	arrowDown = []string{"#######", ".#####.", "..###..", "...#..."}
	arrowUp   = []string{"...#...", "..###..", ".#####.", "#######"}
)

// selectBox : un libellé et, à droite, une liste déroulante, fermée : une case en relief
// avec l'option courante (at) et une flèche. Un clic sur la case la déroule (drawDrop),
// par-dessus le reste ; un clic sur une option la choisit (set reçoit sa place), ailleurs
// referme la liste. Une pastille « i » suit le libellé quand info n'est pas vide. Rend la
// hauteur de la ligne.
func (s *settings) selectBox(y int, key, label, info string, options []string, at int, set func(int)) int {
	x0, xr := s.p(setM), s.p(setW-setM)
	rowH := s.p(22)
	cell := s.lineH(styleBody) - s.p(2)
	ty := y + (rowH-cell)/2
	lw := s.text(x0, ty, label, styleBody, colText)
	s.infoMark(image.Rect(x0, y, x0+lw, y+rowH), ty, info)
	at = max(0, min(len(options)-1, at))
	box := image.Rect(xr-s.p(selectW), y, xr, y+rowH)
	open := s.dropKey == key
	bg := colButton
	if open || s.hovered(box) {
		bg = colButtonHi
	}
	in := box.Inset(s.k)
	s.fillRect(in, bg)
	s.fillRect(image.Rect(in.Min.X, in.Min.Y, in.Max.X, in.Min.Y+s.k), colRim)
	s.notchRect(box, colInk)
	s.text(box.Min.X+s.p(8), ty, s.fit(options[at], styleBody, s.p(selectW-32)), styleBody, colText)
	arrow := arrowDown
	if open {
		arrow = arrowUp
	}
	s.glyph(box.Max.X-s.p(8+len(arrow[0])), y+(rowH-s.p(len(arrow)))/2, arrow, colText)
	s.onClick(box, func() {
		if s.dropKey == key {
			s.dropKey = ""
		} else {
			s.dropKey = key
		}
	})
	if open {
		s.drop = dropList{key: key, box: box, options: options, at: at, set: set}
	}
	return rowH + s.p(6)
}

// drawDrop déroule la liste ouverte sous sa case, par-dessus tout le contenu : une ligne
// par option, l'option courante surlignée. Un clic sur une option la choisit et referme
// la liste.
func (s *settings) drawDrop() {
	d := &s.drop
	if d.key == "" {
		if s.dropKey != "" { // sa case n'est plus là : la liste non plus
			s.dropKey = ""
		}
		return
	}
	rowH := s.p(20)
	d.list = image.Rect(d.box.Min.X, d.box.Max.Y-s.k, d.box.Max.X, d.box.Max.Y-s.k+len(d.options)*rowH+2*s.k)
	s.onClick(d.list, func() {}) // un clic sur le cadre ne va pas à ce qu'il couvre
	s.fillRect(d.list, colWell)
	s.frameRect(d.list, colRule)
	cell := s.lineH(styleBody) - s.p(2)
	for i, o := range d.options {
		r := image.Rect(d.list.Min.X+s.k, d.list.Min.Y+s.k+i*rowH, d.list.Max.X-s.k, d.list.Min.Y+s.k+(i+1)*rowH)
		switch {
		case i == d.at:
			s.fillRect(r, colRowSel)
		case s.hovered(r):
			s.fillRect(r, colRowHover)
		}
		s.text(r.Min.X+s.p(7), r.Min.Y+(rowH-cell)/2, s.fit(o, styleBody, r.Dx()-s.p(14)), styleBody, colText)
		at, set := d.at, d.set
		s.onClick(r, func() {
			s.dropKey = ""
			if i != at && set != nil {
				set(i)
			}
		})
	}
}

// slider : libellé et valeur sur une ligne, la glissière dessous, à n positions dont
// at est la courante. La poignée est un petit clawd, de la hauteur de la glissière ;
// l'herbe pousse dans la rainure jusqu'à lui. Un appui n'importe où sur la glissière
// y amène le clawd, qu'on peut ensuite faire glisser. set reçoit la nouvelle
// position ; nil : grisée, ne répond pas. Rend la hauteur du tout.
func (s *settings) slider(y int, key, name, value string, n, at int, set func(int)) int {
	return s.sliderInfo(y, key, name, "", value, n, at, set)
}

// sliderInfo : slider, avec une pastille « i » après le libellé quand info n'est pas vide
// (voir infoMark).
func (s *settings) sliderInfo(y int, key, name, info, value string, n, at int, set func(int)) int {
	x0, xr := s.p(setM), s.p(setW-setM)
	on := set != nil
	nameCol, valueCol, id := colText, colAccent, uint8(picClawd)
	if !on {
		nameCol, valueCol, id = colMuted, colMuted, picClawdOff
	}
	top := y
	nw := s.text(x0, y, name, styleBody, nameCol)
	s.infoMark(image.Rect(x0, y, x0+nw, y+s.lineH(styleBody)-s.p(2)), y, info)
	s.textRight(xr, y, value, styleBody, valueCol)
	y += s.lineH(styleBody) + s.p(2)

	hw, hh := s.p(30), s.p(21) // la taille du clawd au repos, s'il n'a pas pu être chargé
	if pic := s.pics[id]; pic != nil {
		hw, hh = pic.Rect.Dx(), pic.Rect.Dy()
	}
	row := image.Rect(x0, y, xr, y+hh)
	lo, hi := x0+hw/2, xr-(hw-hw/2) // le centre du clawd à la première et à la dernière position
	at = max(0, min(n-1, at))
	cx := lo
	if n > 1 {
		cx = lo + (hi-lo)*at/(n-1)
	}
	gh := s.p(6)
	groove := image.Rect(x0, y+(hh-gh)/2, xr, y+(hh-gh)/2+gh)
	edge := colRule
	if on && (s.dragKey == key || s.hovered(row)) {
		edge = colMuted
	}
	s.fillRect(groove, colWell)
	if grass := image.Rect(groove.Min.X+s.k, groove.Min.Y+s.k, cx, groove.Max.Y-s.k); on {
		s.fillRect(grass, colGrass)
		s.fillRect(image.Rect(grass.Min.X, grass.Min.Y, grass.Max.X, grass.Min.Y+s.k), colGrassHi)
	} else {
		s.fillRect(grass, colFaint)
	}
	s.frameRect(groove, edge)
	if n > 1 && n <= 16 { // les crans, sous la rainure, quand ils ne sont pas trop serrés
		for i := range n {
			tx := lo + (hi-lo)*i/(n-1) - (s.k+1)/2
			s.fillRect(image.Rect(tx, groove.Max.Y+s.p(2), tx+s.k, groove.Max.Y+s.p(4)), colRule)
		}
	}
	if s.pics[id] != nil {
		s.pic(image.Pt(cx-hw/2, y), id)
	} else {
		s.fillRect(image.Rect(cx-hw/2, y, cx-hw/2+hw, y+hh), colClawd)
	}
	s.sliders = append(s.sliders, sliderHit{key: key, r: row, lo: lo, hi: hi, n: n, at: at, set: set})
	return y + hh + s.p(6) - top
}

// build compose la fenêtre et renvoie sa hauteur. Les zones cliquables sont
// reconstruites en même temps que l'image : elles sont toujours à jour.
func (s *settings) build(now time.Time) (height int) {
	a := s.a
	s.ops, s.hits, s.sliders, s.info, s.drop = s.ops[:0], s.hits[:0], s.sliders[:0], infoTip{}, dropList{}
	s.edit.box = image.Rectangle{} // reposé par field si le champ est toujours là
	x0, xr := s.p(setM), s.p(setW-setM)

	// sous l'en-tête fixe (le titre, la croix : header), qui couvre le haut du contenu
	y := s.headerH()

	// --- Claude Code
	panel, y := s.beginPanel(y)
	y = s.section(y, "Claude Code")
	if s.legacyHook != "" {
		y += s.hint(y, legacyHookNotice, colAmber)
	} else {
		y += s.hint(y, "Les hooks viennent du plugin : claude plugin install peons --marketplace aero-md/peons", colMuted)
	}
	y = s.endPanel(panel, y)

	// --- Affichage
	panel, y = s.beginPanel(y)
	y = s.section(y, "Affichage")
	y += s.checkboxInfo(y, "Toujours au premier plan", "Toujours afficher les clawd par-dessus les autres fenêtres du bureau.",
		!a.prefs.NotOnTop, func() { a.setOnTop(a.prefs.NotOnTop) })
	y += s.p(4) // comme entre « Taille de l'île automatique » et son curseur
	y += s.sliderInfo(y, "scale", "Taille des clawd", "1× : un pixel d'écran par pixel du sprite, 2× : deux, etc.",
		fmt.Sprintf("%d×", a.scale), maxScale-minScale+1, a.scale-minScale, func(i int) { a.setScale(minScale + i) })
	if a.shown && a.ui < a.scale { // un avertissement, pas une explication : il reste en clair
		y += s.hint(y, fmt.Sprintf("Réduite à %d× : à %d×, les clawd ne tiendraient pas dans la largeur de l'écran. Elle remonte toute seule quand la place revient.", a.ui, a.scale), colAmber)
	}
	y += s.p(8)

	tipSteps := int(math.Round((maxTipSize-minTipSize)/tipStep)) + 1
	y += s.sliderInfo(y, "tip", "Taille de l'étiquette", "L'étiquette qui apparaît au survol d'un clawd, pour afficher les informations de la session.",
		fmtTipSize(a.tipSize), tipSteps, int(math.Round((a.tipSize-minTipSize)/tipStep)), func(i int) { a.setTipSize(minTipSize + float64(i)*tipStep) })
	y += s.p(8)

	// l'île, puis ce qui n'a de sens qu'avec elle : grisé quand elle est cachée
	island := !a.prefs.HideIsland
	y += s.checkboxInfo(y, "Afficher l'île", "Afficher ou masquer l'île. Quand elle est masquée, les clawd flottent dans le vide. Pensé pour les caler sur le bas de l'écran ou sur la barre des tâches.",
		island, func() { a.setIslandHidden(!a.prefs.HideIsland) })
	var toggleAuto, toggleAlways func()
	var setSections func(int)
	if island {
		toggleAuto = func() { a.setIslandAuto(a.prefs.IslandManual) }
		toggleAlways = func() { a.setAlways(!a.prefs.AlwaysShow) }
		if a.prefs.IslandManual {
			setSections = func(i int) { a.setIslandSections(i + 1) }
		}
	}
	y += s.checkbox(y, "Taille de l'île automatique", !a.prefs.IslandManual, toggleAuto)
	y += s.p(4)
	sections := a.islandSections(max(1, len(a.views)))
	islandInfo := "Une section de plus allonge l'île de 16 pixels du sprite."
	if !a.prefs.IslandManual {
		islandInfo = "Taille automatique : elle grandit avec le nombre de clawd."
	}
	y += s.sliderInfo(y, "island", "Sections de l'île", islandInfo, fmt.Sprintf("%d", sections), maxSections, sections-1, setSections)
	y += s.p(8)
	y += s.checkboxInfo(y, "Toujours afficher", "Affiche l'île, vide, même sans session.", a.prefs.AlwaysShow, toggleAlways)
	if hatsEnabled {
		y += s.checkboxInfo(y, "Chapeau automatique", "À son apparition, un clawd a un chapeau aléatoire.",
			a.prefs.AutoHat, func() { a.setAutoHat(!a.prefs.AutoHat) })
	}
	y += s.selectBox(y, "pickaxe", "Pioche par défaut", "Le matériau de la pioche des clawd hors équipe. Les équipes prennent d'abord les autres matériaux, pour qu'on les distingue.",
		pickaxeLabels(), pickaxeIndex(pickaxeColor(a.prefs.Pickaxe)), func(i int) { a.setPickaxe(pickaxes[i].color) })
	y += s.selectBox(y, "theme", "Thème de cette fenêtre", "L'habillage de la fenêtre de réglages.",
		themeLabels(), themeIndex(a.prefs.Theme), func(i int) { a.setTheme(themes[i].key) })
	y = s.endPanel(panel, y)

	// --- Comportement
	panel, y = s.beginPanel(y)
	y = s.section(y, "Comportement")
	y += s.hint(y, "Après une réponse, le clawd est content. Passé chaque délai, il passe à l'humeur suivante (neutre, puis triste), jusqu'à s'endormir.", colMuted)
	y += s.p(8)
	spans := []struct {
		key, name string
		d         time.Duration
		set       func(time.Duration)
	}{
		{"happy", "Content pendant", a.cfg.HappyFor, a.setHappy},
		{"neutral", "Neutre pendant", a.cfg.NeutralFor, a.setNeutral},
		{"sad", "Triste pendant", a.cfg.SadFor, a.setSad},
	}
	for _, sp := range spans {
		set := sp.set
		y += s.slider(y, sp.key, sp.name, fmtSpan(sp.d), len(spanSteps)+2, spanIndex(sp.d),
			func(i int) { set(spanDur(i)) })
	}
	y += s.p(8)
	expire := a.store.Expire
	if expire <= 0 {
		expire = session.ExpireAfter
	}
	y += s.sliderInfo(y, "expire", "Part après", "Une session sans aucun événement (prompt, outil, réponse, sous-agent) depuis ce délai est oubliée : son clawd s'en va, et revient à la prochaine sollicitation. Un terminal fermé, lui, est repéré tout de suite. Vaut aussi pour les équipes et les chapeaux d'une session pas revue depuis le lancement de Peons.",
		fmtExpire(expire), len(expireSteps)+1, stepIndex(expireSteps, expire),
		func(i int) { a.setExpire(stepDur(expireSteps, i)) })
	y = s.endPanel(panel, y)

	// --- Sessions
	all := a.store.Visible(now) // les mêmes que sur l'île
	panel, y = s.beginPanel(y)
	y = s.section(y, fmt.Sprintf("Sessions (%d)", len(all)))
	if len(all) == 0 {
		y += s.hint(y, "Aucune session Claude Code pour l'instant. Elle apparaît à son prochain événement (prompt, outil, réponse).", colMuted)
	}
	chosen := a.effective(all)
	const maxRows = 8
	rowH := s.p(22)
	for i := len(all) - 1; i >= 0 && len(all)-1-i < maxRows; i-- { // la plus récente d'abord
		sess := all[i]
		snap := sess.Snapshot(now)
		look := a.cfg.Resolve(snap, now)
		rr := image.Rect(x0-s.p(6), y, xr+s.p(6), y+rowH)
		switch {
		case sess == chosen:
			s.fillRect(rr, colRowSel)
		case s.hovered(rr):
			s.fillRect(rr, colRowHover)
		}
		dot := s.p(8)
		s.fillRect(image.Rect(x0, y+(rowH-dot)/2, x0+dot, y+(rowH-dot)/2+dot), stateColor(snap, look))
		ty := y + (rowH-s.lineH(styleBody)+s.p(2))/2
		state := stateLabel(snap) + " · " + fmtDur(now.Sub(snap.Since))
		nameX := x0 + dot + s.p(8)
		name := s.fit(nameOf(sess), styleBold, xr-s.measure(state, styleBody)-s.p(12)-nameX)
		s.text(nameX, ty, name, styleBold, colText)
		s.textRight(xr, ty, state, styleBody, colMuted)
		id := sess.ID
		s.onClick(rr, func() { a.selected = id })
		y += rowH
	}
	if len(all) > maxRows {
		s.text(x0, y+s.p(2), fmt.Sprintf("… et %d autres", len(all)-maxRows), styleSmall, colMuted)
		y += s.lineH(styleSmall) + s.p(2)
	}
	y = s.endPanel(panel, y)

	// --- Détail de la session choisie, repliable
	if chosen != nil && a.prefs.DetailFolded {
		panel, y = s.beginPanel(y)
		y = s.endPanel(panel, s.foldSection(y, "Détail : "+nameOf(chosen), true, a.toggleDetail))
	} else if chosen != nil {
		snap := chosen.Snapshot(now)
		look := a.cfg.Resolve(snap, now)
		panel, y = s.beginPanel(y)
		y = s.foldSection(y, "Détail : "+nameOf(chosen), false, a.toggleDetail)
		colX := x0 + s.p(128)
		row := func(name, value string) {
			s.text(x0, y, name, styleBody, colMuted)
			s.text(colX, y, s.fit(value, styleBody, xr-colX), styleBody, colText)
			y += s.lineH(styleBody)
		}
		row("État", stateLabel(snap))
		row("Humeur", emotionLabel(look.Emotion))
		row("Depuis", fmtDur(now.Sub(snap.Since)))
		row("Ouverte depuis", fmtDur(now.Sub(chosen.Opened)))
		if u, ok := chosen.Context(); ok {
			row("Contexte", fmt.Sprintf("%d %% (%s restants)", int(u.Fraction()*100+0.5), fmtTokens(u.Remaining())))
		}
		if chosen.Tool != "" {
			row("Outil en cours", chosen.Tool)
		}
		// les mêmes que les particules au-dessus du clawd (vivants, pas encore oubliés)
		row("Sous-agents", fmtAgents(chosen.AgentStates(now, snap.Activity == mood.Idle)))
		if len(chosen.Recent) > 0 {
			y += s.p(4)
			s.text(x0, y, "Récent", styleBody, colMuted)
			y += s.lineH(styleBody)
			for i := len(chosen.Recent) - 1; i >= 0 && len(chosen.Recent)-1-i < 4; i-- {
				s.text(x0+s.p(8), y, s.fit("· "+chosen.Recent[i], styleSmall, xr-x0-s.p(8)), styleSmall, colText)
				y += s.lineH(styleSmall)
			}
		}
		y = s.endPanel(panel, y)
	}

	// --- Paramètres avancés, repliés par défaut (ctxwindow.go)
	y = s.advanced(y, all)
	if s.edit.key != "" && s.edit.box.Empty() { // son champ a disparu (panneau replié…) : la saisie aussi
		s.cancelEdit()
	}

	// --- Pied, sur la terre
	label := "Quitter peons"
	bw := s.measure(label, styleBody) + s.p(24)
	s.button(image.Rect(xr-bw, y, xr, y+s.p(22)), label, func() { quit.Store(true) })
	s.drawInfo() // la bulle d'un (i) survolé, par-dessus tout le reste
	s.drawDrop() // la liste déroulante ouverte, par-dessus la bulle
	s.header()
	return y + s.p(22) + s.p(14)
}

// headerH : la hauteur de l'en-tête fixe (titre et croix), en haut de la fenêtre.
func (s *settings) headerH() int { return s.p(14) + s.lineH(styleTitle) + s.p(8) }

// closeRect : le bouton qui ferme la fenêtre, dans le coin haut-droit, aux mesures du
// bouton de Windows 10 (46×30 à 100 %) ; coordonnées de la fenêtre.
func (s *settings) closeRect() image.Rectangle {
	return image.Rect(s.W-s.p(46), 0, s.W, s.p(30))
}

// closeCross : la croix de Windows 10, deux diagonales fines de 10×10 (à 100 %).
const closeCross = 10

// header : l'en-tête fixe, par-dessus le contenu qui défile : le fond, le titre (une ombre
// d'un pixel de police le détache), la croix qui ferme, et le cadre de la fenêtre. Il sert
// de barre de titre : on y attrape la fenêtre pour la déplacer (settingsWndProc).
func (s *settings) header() {
	n := len(s.ops)
	x0 := s.p(setM)
	s.ops = append(s.ops, op{kind: opBackdrop, r: image.Rect(0, 0, s.W, s.headerH())})
	y, shadow := s.p(14), s.p(styleSize[styleTitle])
	s.text(x0+shadow, y+shadow, "Peons", styleTitle, colInk)
	s.text(x0, y, "Peons", styleTitle, colText)
	// la croix de Windows, sur un fond de bouton, rouge au survol
	r := s.closeRect()
	bg := colButton
	if s.hasMouse && s.mouse.In(r) {
		bg = colCloseHi
	}
	s.fillRect(r, bg)
	// délimitée comme la fenêtre : un trait à gauche et en bas (en haut et à droite, le cadre)
	s.fillRect(image.Rect(r.Min.X, r.Min.Y, r.Min.X+s.k, r.Max.Y), colRule)
	s.fillRect(image.Rect(r.Min.X, r.Max.Y-s.k, r.Max.X, r.Max.Y), colRule)
	n0 := s.p(closeCross)
	gx, gy := r.Min.X+(r.Dx()-n0)/2, r.Min.Y+(r.Dy()-n0)/2
	for i := range n0 / s.k { // un pixel d'art par pas, sur les deux diagonales
		d := s.p(i)
		s.fillRect(image.Rect(gx+d, gy+d, gx+d+s.k, gy+d+s.k), colText)
		s.fillRect(image.Rect(gx+n0-s.k-d, gy+d, gx+n0-d, gy+d+s.k), colText)
	}
	// le bord de la fenêtre, par-dessus tout : un trait sombre dehors, un filet dedans
	win := image.Rect(0, 0, s.W, s.H)
	s.frameRect(win, colInk)
	s.frameRect(win.Inset(s.k), colRule)
	for i := n; i < len(s.ops); i++ {
		s.ops[i].fixed = true
	}
}

// infoTip : la bulle d'une pastille « i » survolée (infoMark) ; vide : aucune.
type infoTip struct {
	text string
	zone image.Rectangle // le libellé et sa pastille : la bulle se pose juste dessous
	box  image.Rectangle // la bulle dessinée (drawInfo)
}

// drawInfo dessine la bulle de la pastille survolée, collée sous sa ligne, alignée sur le
// libellé et au moins aussi large que libellé et pastille : la souris passe de l'un à
// l'autre sans la perdre. Elle est retenue (lastInfo) pour rester ouverte à son survol.
func (s *settings) drawInfo() {
	if s.info.text == "" {
		s.lastInfo = infoTip{}
		return
	}
	pad := s.p(6)
	z := s.info.zone
	maxW := s.p(setW-setM) - z.Min.X - 2*pad
	lines := wrap(s.info.text, func(l string) bool { return s.measure(l, styleSmall) <= maxW })
	w := 0
	for _, l := range lines {
		w = max(w, s.measure(l, styleSmall))
	}
	lh := s.lineH(styleSmall)
	box := image.Rect(z.Min.X-pad, z.Max.Y, max(z.Min.X+w+pad, z.Max.X), z.Max.Y+len(lines)*lh+2*pad)
	s.info.box = box
	s.lastInfo = s.info
	s.onClick(box, func() {}) // un clic sur la bulle ne va pas à ce qu'elle couvre
	s.fillRect(box, colWell)
	s.frameRect(box, colRule)
	for i, l := range lines {
		s.text(box.Min.X+pad, box.Min.Y+pad+i*lh, l, styleSmall, colText)
	}
}

// fmtAgents : le nombre de sous-agents vivants et ce qu'ils font : « aucun »,
// « 2 (au travail) », « 3 (2 au travail, 1 inactif) ». Attendus : la session
// principale a fini son tour et ne fait plus que les attendre.
func fmtAgents(states []session.AgentState) string {
	if len(states) == 0 {
		return "aucun"
	}
	count := map[session.AgentKind]int{}
	for _, st := range states {
		count[st.Kind]++
	}
	var parts []string
	for _, k := range []session.AgentKind{session.AgentWorking, session.AgentThrottle, session.AgentIdle} {
		n := count[k]
		if n == 0 {
			continue
		}
		label := map[session.AgentKind]string{session.AgentWorking: "au travail", session.AgentThrottle: "attendu", session.AgentIdle: "inactif"}[k]
		if n > 1 && k != session.AgentWorking {
			label += "s"
		}
		if len(count) > 1 {
			label = fmt.Sprintf("%d %s", n, label)
		}
		parts = append(parts, label)
	}
	return fmt.Sprintf("%d (%s)", len(states), strings.Join(parts, ", "))
}

// toggleDetail replie ou déplie le panneau « Détail » des réglages (retenu dans prefs.json).
func (a *app) toggleDetail() {
	a.prefs.DetailFolded = !a.prefs.DetailFolded
	a.savePrefs()
}

// spanSteps : les durées que proposent les glissières « … pendant », en minutes : de
// minute en minute jusqu'à 10, puis de cinq en cinq jusqu'à 120.
var spanSteps = func() (steps []int) {
	for m := 1; m <= 10; m++ {
		steps = append(steps, m)
	}
	for m := 15; m <= 120; m += 5 {
		steps = append(steps, m)
	}
	return steps
}()

// Les glissières « … pendant » ont en plus un cran tout à gauche : 0 min, la phase est
// sautée. Leurs crans : 0, spanSteps, toujours.

// spanIndex : la position de la glissière « … pendant » la plus proche de d.
func spanIndex(d time.Duration) int {
	if d <= 0 {
		return 0
	}
	return 1 + stepIndex(spanSteps, d)
}

// spanDur : la durée du cran i d'une glissière « … pendant ».
func spanDur(i int) time.Duration {
	if i <= 0 {
		return 0
	}
	return stepDur(spanSteps, i-1)
}

// expireSteps : les délais que propose la glissière « Part après », en minutes : de
// 30 min à 24 h, de plus en plus espacés, puis « jamais ».
var expireSteps = []int{30, 45, 60, 90, 120, 180, 240, 360, 480, 720, 1440}

// Les glissières de durée ont un cran de plus que leurs steps, au bout : mood.Forever
// (« toujours » pour les humeurs, « jamais » pour le départ).

// stepDur : la durée du cran i d'une glissière de durée.
func stepDur(steps []int, i int) time.Duration {
	if i >= len(steps) {
		return mood.Forever
	}
	return time.Duration(steps[i]) * time.Minute
}

// stepIndex : la position, parmi steps (en minutes) et le cran Forever qui les suit, la
// plus proche de d (qui peut venir d'un drapeau ou de prefs.json et ne tomber sur aucune).
func stepIndex(steps []int, d time.Duration) int {
	if d >= mood.Forever {
		return len(steps)
	}
	best := 0
	for i, m := range steps {
		if math.Abs(d.Minutes()-float64(m)) < math.Abs(d.Minutes()-float64(steps[best])) {
			best = i
		}
	}
	return best
}

// fmtExpire : « 45 min », « 2 h », « 1 h 30 min », « jamais ».
func fmtExpire(d time.Duration) string {
	if d >= mood.Forever {
		return "jamais"
	}
	d = d.Round(time.Minute)
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d%time.Hour == 0:
		return fmt.Sprintf("%d h", int(d.Hours()))
	}
	return fmt.Sprintf("%d h %02d min", int(d.Hours()), int(d.Minutes())%60)
}

// effective : parmi all, la session choisie, sinon la plus récemment active.
func (a *app) effective(all []*session.Session) *session.Session {
	var best *session.Session
	for _, s := range all {
		if s.ID == a.selected {
			return s
		}
		if best == nil || s.Last.After(best.Last) {
			best = s
		}
	}
	return best
}

func nameOf(s *session.Session) string {
	if s.Project != "" {
		return s.Project
	}
	return s.ID
}

// stateLabel : ce que fait la session, sans son humeur (qui a sa ligne à elle, et se
// voit aux yeux du clawd) : « travaille », « attend une réponse », « compacte son
// contexte », « attend ses sous-agents » (son tour fini, des sous-agents tournent
// encore), sinon « inactif ».
func stateLabel(snap mood.Snapshot) string {
	switch snap.Activity {
	case mood.Working:
		return "travaille"
	case mood.Awaiting:
		return "attend une réponse"
	case mood.Compacting:
		return "compacte son contexte"
	}
	if snap.Waiting {
		return "attend ses sous-agents"
	}
	return "inactif"
}

func emotionLabel(e mood.Emotion) string {
	switch e {
	case mood.Happy:
		return "content"
	case mood.Sad:
		return "triste"
	case mood.Sleeping:
		return "endormi"
	}
	return "neutre"
}

func stateColor(snap mood.Snapshot, look mood.Look) color.NRGBA {
	switch snap.Activity {
	case mood.Working:
		return colWorking
	case mood.Awaiting:
		return colAmber
	case mood.Compacting:
		return colCompact
	}
	switch look.Emotion {
	case mood.Happy:
		return colGreen
	case mood.Sad:
		return colSad
	case mood.Sleeping:
		return colAsleep
	}
	return colMuted
}

// fmtDur : « 12 s », « 3 min 05 s », « 1 h 02 min ».
func fmtDur(d time.Duration) string {
	d = max(d, 0).Round(time.Second)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d s", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d min %02d s", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%d h %02d min", int(d.Hours()), int(d.Minutes())%60)
}

// fmtSpan : durée de réglage, en minutes quand elle est ronde (« 0 min » : phase sautée) ;
// « toujours ».
func fmtSpan(d time.Duration) string {
	if d >= mood.Forever {
		return "toujours"
	}
	if d%time.Minute == 0 {
		return fmt.Sprintf("%d min", int(d/time.Minute))
	}
	return fmtDur(d)
}

// wrap coupe un texte en lignes que fits accepte, aux espaces (un mot seul trop long
// reste entier sur sa ligne).
func wrap(s string, fits func(string) bool) []string {
	var lines []string
	line := ""
	for _, w := range strings.Fields(s) {
		if line != "" && !fits(line+" "+w) {
			lines = append(lines, line)
			line = ""
		}
		if line != "" {
			line += " "
		}
		line += w
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}

// toCanvas : img telle qu'elle se compose dans le canevas (alpha prémultiplié, rouge
// et bleu échangés), agrandie k fois au plus proche voisin.
func toCanvas(img *image.NRGBA, k int) *image.RGBA {
	b := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx()*k, b.Dy()*k))
	for y := 0; y < out.Rect.Dy(); y++ {
		for x := 0; x < out.Rect.Dx(); x++ {
			s := img.Pix[img.PixOffset(b.Min.X+x/k, b.Min.Y+y/k):]
			out.SetRGBA(x, y, bgr(color.NRGBA{s[0], s[1], s[2], s[3]}))
		}
	}
	return out
}

// opaqueBounds : le plus petit rectangle qui contient tous les pixels non transparents.
func opaqueBounds(img *image.NRGBA) image.Rectangle {
	var r image.Rectangle
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if img.Pix[img.PixOffset(x, y)+3] != 0 {
				r = r.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return r
}

// handlePics : la poignée des glissières, le clawd rogné à ce qui est dessiné (un peu
// plus large que haut : bras compris) et agrandi k fois ; et sa version grisée, pour
// une glissière qui ne répond pas.
func handlePics(clawd *image.NRGBA, k int) (on, off *image.RGBA) {
	crop := clawd.SubImage(opaqueBounds(clawd)).(*image.NRGBA)
	dim := image.NewNRGBA(crop.Rect)
	for y := crop.Rect.Min.Y; y < crop.Rect.Max.Y; y++ {
		for x := crop.Rect.Min.X; x < crop.Rect.Max.X; x++ {
			c := crop.NRGBAAt(x, y)
			// délavé et assombri, mais opaque : la rainure ne doit pas se voir à travers
			gray := (299*int(c.R) + 587*int(c.G) + 114*int(c.B)) / 1000
			mix := func(v uint8) uint8 { return uint8((3*int(v) + 7*gray) * 55 / 1000) }
			dim.SetNRGBA(x, y, color.NRGBA{mix(c.R), mix(c.G), mix(c.B), c.A})
		}
	}
	return toCanvas(crop, k), toCanvas(dim, k)
}
