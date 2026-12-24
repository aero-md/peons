// readme-gifs régénère les GIF du README (docs/img/*.gif) à partir des vrais
// assets embarqués : le personnage (internal/avatar), l'île (internal/terrain), la
// désagrégation (internal/snap) et les sprites du portail et des sous-agents. Rien
// n'est dessiné à la main : chaque image est composée comme l'application le fait
// (cmd/peons : geometry.go, run.go), hors écran, en Go pur.
//
//	go run ./tools/readme-gifs            # écrit dans docs/img
//	go run ./tools/readme-gifs -out <dossier>
//
// cmd/peons est un package main : la composition de la fenêtre (disposition de
// l'île, placement des bonhommes, portail, particules de sous-agents) y est
// reproduite ici à l'identique plutôt qu'importée ; si elle change là-bas, la
// refléter ici.
//
// Les GIF sont agrandis au plus proche sur un fond uni (la transparence d'un GIF est
// à 1 bit : l'île et la poussière y seraient crénelées, et un fond sombre mangerait
// la poussière). Chaque image n'embarque que la zone modifiée depuis la précédente.
package main

import (
	"flag"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/png"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"time"

	"peons/assets"
	"peons/internal/avatar"
	"peons/internal/burst"
	"peons/internal/equip"
	"peons/internal/gears"
	"peons/internal/session"
	"peons/internal/snap"
	"peons/internal/team"
	"peons/internal/terrain"
)

// Constantes de cmd/peons (run.go, geometry.go) reprises telles quelles.
const (
	spriteW     = 32
	islandPad   = 4
	maxSections = 60

	portalDur    = 900 * time.Millisecond
	portalOpen   = 280 * time.Millisecond
	portalShut   = 680 * time.Millisecond
	fallStart    = 200 * time.Millisecond
	fallEnd      = 650 * time.Millisecond
	agentBase    = 29
	agentStag    = 3
	agentStep    = 10
	agentCell    = 7
	gearBase     = 24 // bas des engrenages du /resume, au-dessus de la ligne des pieds
	step         = 50 * time.Millisecond // pas d'échantillonnage : le pgcd des périodes du manifest
	blinkStep    = 10 * time.Millisecond // pas des poses seules : un clignement (130 ms) tombe n'importe où, à 10 ms près (les délais d'un GIF)
	dustStep     = 40 * time.Millisecond // cadence de la désagrégation et du portail dans l'app
	topMargin    = 2                     // pixels d'art au-dessus de ce que dessine le personnage
	bottomMargin = 3                     // pixels d'art sous l'île
)

// background : fond uni, ni noir (la poussière brune disparaîtrait) ni blanc (les
// bulles et le panneau blancs aussi) : un ciel moyen, lisible sur GitHub clair et sombre.
var background = color.NRGBA{0x9f, 0xc3, 0xdf, 0xff}

// world regroupe tout ce qu'il faut pour composer une scène.
type world struct {
	char    *avatar.Character
	terr    *terrain.Terrain
	portal  *image.NRGBA
	gears   *gears.Animation
	agents  map[session.AgentKind]*image.NRGBA
	slot    int             // avatar.Spacing : écart d'un corps au suivant
	reach   image.Rectangle // avatar.Reach
	// kit : l'équipement des équipes (pioche, casque) ; teamSlot, teamReach : l'écart et
	// l'emprise quand des équipes sont là (geometry.go : teamCrowdOf)
	kit       *equip.Set
	teamSlot  int
	teamReach image.Rectangle
	epoch   time.Time       // « maintenant » pour le flottement des sous-agents
	topArt  int             // pixels d'art au-dessus de la ligne des pieds
	bodyTop int             // hauteur du corps neutre
}

func load() *world {
	must := func(err error) {
		if err != nil {
			panic(err)
		}
	}
	w := &world{epoch: time.Unix(1_800_000_000, 0)}
	var err error
	w.char, err = avatar.Load(assets.FS, "characters/clawd")
	must(err)
	w.terr, err = terrain.Load(assets.FS, "terrain")
	must(err)
	w.portal, err = avatar.LoadImage(assets.FS, avatar.FXDir+"/portal.png")
	must(err)
	w.gears, err = gears.Load(assets.FS)
	must(err)
	w.agents = map[session.AgentKind]*image.NRGBA{}
	for kind, name := range map[session.AgentKind]string{
		session.AgentIdle: "agent_idle", session.AgentWorking: "agent_working", session.AgentThrottle: "agent_throttle",
	} {
		w.agents[kind], err = avatar.LoadImage(assets.FS, avatar.FXDir+"/"+name+".png")
		must(err)
	}
	w.slot, w.reach = w.char.Spacing(), w.char.Reach()
	w.kit, err = equip.Load(assets.FS, w.char)
	must(err)
	w.teamSlot, w.teamReach = w.kit.Spacing(true), w.char.ReachWith(w.kit.Extras(true, false))
	ls, err := w.char.Layers("normal", w.char.At("normal", 0), "neutral")
	must(err)
	w.bodyTop = ls[0].Image.Bounds().Dy()
	// de quoi contenir toutes les poses (bulle, piston, roche qui tombe…), le portail
	// (au-dessus de la tête), les engrenages et les particules de sous-agents
	w.topArt = max(-w.reach.Min.Y, -w.teamReach.Min.Y, w.bodyTop+2+w.portal.Bounds().Dy(), gearBase+w.gears.Size().Y,
		agentBase+agentStag+1+w.agents[session.AgentIdle].Bounds().Dy()) + topMargin
	return w
}

// cycle : un tour complet d'un corps et de ses effets (ppcm de leurs boucles), lu
// dans le manifest. Les effets qui figent le reste (la roche du minage, une minute
// par tour) n'y entrent pas : miningClip s'en charge.
func (wd *world) cycle(body string) time.Duration {
	b := wd.char.Bodies[body]
	c := time.Duration(1)
	if len(b.Frames) > 1 {
		c = lcm(c, b.Period*time.Duration(len(b.Frames)))
	}
	for _, name := range b.FX {
		e := wd.char.FX[name]
		if len(e.Frames) < 2 || slices.Contains(e.Hold, true) {
			continue
		}
		var tour time.Duration
		for _, d := range e.Times {
			tour += d
		}
		c = lcm(c, tour)
	}
	if c == 1 {
		panic(body + " : rien ne bouge, pas de boucle à faire")
	}
	return c
}

// loop : la durée du GIF d'une pose seule. Des tours entiers ; si les yeux clignent,
// assez de tours pour contenir le premier clignement en entier, trop peu pour le
// second (avatar.Blink : le k-ième tombe dans [k·Every+Every/2, (k+1)·Every)).
func (wd *world) loop(body, emotion string) time.Duration {
	c := wd.cycle(body)
	bl := wd.char.Bodies[body].Blink
	if bl == nil || (len(bl.Emotions) > 0 && !slices.Contains(bl.Emotions, emotion)) {
		return c
	}
	n := roundUp(bl.Every+bl.Dur, c)
	if n >= bl.Every+bl.Every/2 {
		panic(fmt.Sprintf("%s/%s : une boucle de %v pourrait contenir deux clignements", body, emotion, n))
	}
	return n
}

// roundUp : le plus petit multiple de unit qui soit au moins d.
func roundUp(d, unit time.Duration) time.Duration { return (d + unit - 1) / unit * unit }

func lcm(a, b time.Duration) time.Duration {
	x, y := a, b
	for y != 0 {
		x, y = y, x%y
	}
	return a / x * b
}

// geometry : disposition horizontale (geometry.go : islandGeometry), en pixels d'art.
type geometry struct {
	sections, islandW, w, islandX, slotsX0 int
}

func (wd *world) geometry(n int) geometry { return wd.geometryWith(n, wd.slot, wd.reach) }

// geometryWith : la disposition pour un écart et une emprise donnés (avec des équipes,
// les bonhommes s'écartent un peu : voir newTeamCanvas).
func (wd *world) geometryWith(n, slot int, reach image.Rectangle) geometry {
	t := wd.terr
	span := func(n int) int { return (n-1)*slot + spriteW }
	g := geometry{sections: min(maxSections, t.SectionsFor(span(max(n, 1))+2*t.Guard))}
	g.islandW = t.Width(g.sections)
	first := (g.islandW - span(max(n, 1))) / 2
	left := min(0, first+reach.Min.X)
	right := max(g.islandW, first+(max(n, 1)-1)*slot+reach.Max.X)
	g.w = right - left + 2*islandPad
	g.islandX = islandPad - left
	g.slotsX0 = g.islandX + first
	return g
}

// canvas : la fenêtre en pixels d'art, île posée, fond uni.
type canvas struct {
	wd       *world
	g        geometry
	w, h     int
	ground   int // ligne des pieds
	island   *image.NRGBA
	numSlots int
	slot     int // écart d'un corps au suivant
	bar      *image.NRGBA // barre des tâches, par-dessus les bonhommes (île cachée) ; nil : aucune
}

func (wd *world) newCanvas(n int) *canvas { return wd.canvasWith(n, wd.slot, wd.reach) }

// newTeamCanvas : une île où vivent des équipes (run.go : syncTeams prend l'écart teamCrowd).
func (wd *world) newTeamCanvas(n int) *canvas { return wd.canvasWith(n, wd.teamSlot, wd.teamReach) }

func (wd *world) canvasWith(n, slot int, reach image.Rectangle) *canvas {
	c := &canvas{wd: wd, g: wd.geometryWith(n, slot, reach), numSlots: n, slot: slot}
	c.ground = wd.topArt
	c.w = c.g.w
	c.h = c.ground + wd.terr.Height() - wd.terr.Feet + bottomMargin
	// l'île : sections centrales variées mais fixes d'un rendu à l'autre
	picks := make([]int, c.g.sections)
	for i := range picks {
		picks[i] = (i*7 + 3) % len(wd.terr.Centers)
	}
	c.island = image.NewNRGBA(image.Rect(0, 0, c.w, c.h))
	src := wd.terr.Build(picks)
	draw.Draw(c.island, src.Bounds().Add(image.Pt(c.g.islandX, c.ground-wd.terr.Feet)), src, image.Point{}, draw.Src)
	return c
}

// newBarCanvas : l'île cachée (réglage « Afficher l'île »), les bonhommes posés sur la
// barre des tâches. Elle est dessinée après eux : dans l'app, le bas de la roche du
// mineur est coupé à la ligne des pieds. Seul décor du README qui ne vienne pas des assets.
func (wd *world) newBarCanvas(n int) *canvas {
	const barH = 11
	c := wd.newCanvas(n)
	c.h = c.ground + barH
	c.island = image.NewNRGBA(image.Rect(0, 0, c.w, c.h))
	c.bar = image.NewNRGBA(c.island.Rect)
	fill := func(x, y, w, h int, col color.NRGBA) {
		draw.Draw(c.bar, image.Rect(x, c.ground+y, x+w, c.ground+y+h), image.NewUniform(col), image.Point{}, draw.Src)
	}
	light := color.NRGBA{0xe8, 0xec, 0xf2, 0xff}
	fill(0, 0, c.w, barH, color.NRGBA{0x1f, 0x24, 0x2e, 0xff})
	for _, p := range []image.Point{{5, 3}, {8, 3}, {5, 6}, {8, 6}} { // le bouton Démarrer
		fill(p.X, p.Y, 2, 2, light)
	}
	for k, col := range []color.NRGBA{{0xf2, 0xc1, 0x4e, 0xff}, {0x4a, 0x9f, 0xe0, 0xff}, {0x5b, 0xb9, 0x74, 0xff}} { // des applications ouvertes
		x := 17 + k*12
		fill(x, 2, 6, 6, col)
		fill(x-1, barH-1, 8, 1, color.NRGBA{0x7f, 0xb4, 0xe6, 0xff})
	}
	for _, x := range []int{0, 3, 7, 10} { // l'horloge
		fill(c.w-18+x, 3, 2, 4, light)
	}
	return c
}

// base : le fond et l'île.
func (c *canvas) base() *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, c.w, c.h))
	draw.Draw(img, img.Bounds(), image.NewUniform(background), image.Point{}, draw.Src)
	draw.Draw(img, img.Bounds(), c.island, image.Point{}, draw.Over)
	return img
}

func (c *canvas) slotX(i int) int { return c.g.slotsX0 + i*c.slot }

// actor dessine le bonhomme de l'emplacement i à l'instant t de la scène.
type actor func(c *canvas, dst *image.NRGBA, i int, t time.Duration)

// layers pose les calques d'une pose dans dst : le corps pose ses pieds sur la ligne du sol (run.go : place).
// Les yeux clignent comme dans run.go, avec une graine propre à l'emplacement.
func (c *canvas) layers(dst *image.NRGBA, i int, body, emotion string, elapsed time.Duration) []avatar.Sprite {
	ch := c.wd.char
	p := ch.At(body, elapsed)
	p.Blink, _ = ch.Blinking(body, emotion, elapsed, blinkSeed(fmt.Sprint("readme-", i)))
	ls, err := ch.Layers(body, p, emotion)
	if err != nil {
		panic(err)
	}
	x0, y0 := c.slotX(i), c.ground-ls[0].Image.Bounds().Dy()
	for _, l := range ls {
		draw.Draw(dst, l.Image.Bounds().Add(image.Pt(x0+l.At.X, y0+l.At.Y)), l.Image, image.Point{}, draw.Over)
	}
	return ls
}

type agent struct {
	id   string
	kind session.AgentKind
}

// pose : un bonhomme dans un corps et une émotion, éventuellement suivi de sous-agents.
// clock convertit le temps de la scène en temps écoulé depuis le début de l'animation.
func pose(body, emotion string, clock func(time.Duration) time.Duration, agents ...agent) actor {
	return func(c *canvas, dst *image.NRGBA, i int, t time.Duration) {
		c.layers(dst, i, body, emotion, clock(t))
		c.drawAgents(dst, i, agents, t)
	}
}

func since(offset time.Duration) func(time.Duration) time.Duration {
	return func(t time.Duration) time.Duration { return t + offset }
}

// crew : la place d'un bonhomme dans une équipe (/peons:crew) : sa couleur, chef ou ouvrier.
type crew struct {
	color team.Color
	chief bool
}

// crewPose : pose, habillée de l'équipement de son équipe (run.go : dress).
func crewPose(body, emotion string, clock func(time.Duration) time.Duration, cr crew, agents ...agent) actor {
	return func(c *canvas, dst *image.NRGBA, i int, t time.Duration) {
		c.dressedLayers(dst, i, body, emotion, clock(t), equip.Outfit{InTeam: true, Team: cr.color, Chief: cr.chief})
		c.drawAgents(dst, i, agents, t)
	}
}

// hatPose : pose, coiffée d'un chapeau (son identifiant dans assets/hats).
func hatPose(body, emotion string, clock func(time.Duration) time.Duration, hat string) actor {
	return func(c *canvas, dst *image.NRGBA, i int, t time.Duration) {
		c.dressedLayers(dst, i, body, emotion, clock(t), equip.Outfit{Hat: hat})
	}
}

// dressedLayers : layers, avec l'équipement : pioche et casque d'équipe, ou chapeau (equip.Set.Dress).
func (c *canvas) dressedLayers(dst *image.NRGBA, i int, body, emotion string, elapsed time.Duration, o equip.Outfit) {
	ch := c.wd.char
	p := ch.At(body, elapsed)
	p.Blink, _ = ch.Blinking(body, emotion, elapsed, blinkSeed(fmt.Sprint("readme-", i)))
	ls, err := ch.Layers(body, p, emotion)
	if err != nil {
		panic(err)
	}
	ls, _ = c.wd.kit.Dress(body, p.Body, ls, o)
	x0, y0 := c.slotX(i), c.ground-ls[0].Image.Bounds().Dy()
	for _, l := range ls {
		draw.Draw(dst, l.Image.Bounds().Add(image.Pt(x0+l.At.X, y0+l.At.Y)), l.Image, image.Point{}, draw.Over)
	}
}

// arrive : rien jusqu'à start, puis le portail et la chute d'un clawd neutre, comme
// dans l'app (portalActor), puis then, dont l'horloge part de l'atterrissage.
func arrive(start time.Duration, then actor) actor {
	fall := portalActor(0)
	return func(c *canvas, dst *image.NRGBA, i int, t time.Duration) {
		switch {
		case t < start:
		case t < start+portalDur:
			fall(c, dst, i, t-start)
		default:
			then(c, dst, i, t-start-portalDur)
		}
	}
}

// act : un acteur qui prend la main à l'instant from (voir seq).
type act struct {
	from time.Duration
	a    actor
}

// seq enchaîne des actes : le dernier dont l'instant est passé dessine.
func seq(acts ...act) actor {
	return func(c *canvas, dst *image.NRGBA, i int, t time.Duration) {
		k := 0
		for j, a := range acts {
			if t >= a.from {
				k = j
			}
		}
		acts[k].a(c, dst, i, t)
	}
}

// after : l'horloge d'une animation qui démarre à from.
func after(from time.Duration) func(time.Duration) time.Duration {
	return func(t time.Duration) time.Duration { return t - from }
}

// drawAgents : une particule par sous-agent vivant, en ligne centrée au-dessus de la tête (run.go : layoutAgents).
func (c *canvas) drawAgents(dst *image.NRGBA, i int, agents []agent, t time.Duration) {
	if len(agents) == 0 {
		return
	}
	now := c.wd.epoch.Add(t)
	step := agentStep
	if n := len(agents); n > 1 {
		if avail := c.w - 2 - agentCell; avail < (n-1)*step {
			step = max(1, avail/(n-1))
		}
	}
	center := c.slotX(i) + spriteW/2
	rowW := (len(agents)-1)*step + agentCell
	start := max(1, min(center-rowW/2, c.w-1-rowW))
	for k, a := range agents {
		img := c.wd.agents[a.kind]
		pw, ph := img.Bounds().Dx(), img.Bounds().Dy()
		period, phase, stagger := agentHover(a.id)
		x := start + k*step + (agentCell-pw)/2
		top := agentBase + stagger + hoverUp(now, period, phase) + ph
		draw.Draw(dst, img.Bounds().Add(image.Pt(x, c.ground-top)), img, image.Point{}, draw.Over)
	}
}

// agentHover, hoverUp, blinkSeed : voir run.go.
func blinkSeed(id string) uint64 {
	h := fnv.New64a()
	h.Write([]byte(id))
	return h.Sum64()
}

func agentHover(id string) (period time.Duration, phase float64, stagger int) {
	h := fnv.New32a()
	h.Write([]byte(id))
	v := h.Sum32()
	return time.Duration(700+v%800) * time.Millisecond, float64((v>>9)%1000) / 1000, int((v >> 20) % (agentStag + 1))
}

func hoverUp(now time.Time, period time.Duration, phase float64) int {
	if math.Mod(float64(now.UnixNano())/float64(period)+phase, 1) < 0.5 {
		return 1
	}
	return 0
}

// portalActor : un nouveau venu tombe d'un portail (run.go : drawPortal), puis reste en pose neutre.
func portalActor(start time.Duration) actor {
	return func(c *canvas, dst *image.NRGBA, i int, t time.Duration) {
		if t < start {
			return
		}
		t -= start
		if t >= portalDur { // installé : vue normale
			c.layers(dst, i, "normal", "neutral", t-portalDur)
			return
		}
		buf := image.NewNRGBA(dst.Rect)
		wd := c.wd
		slotX := c.slotX(i)
		centerX := slotX + spriteW/2
		ls, _ := wd.char.Layers("normal", wd.char.At("normal", 0), "neutral")
		landTop := c.ground - ls[0].Image.Bounds().Dy()
		ph := wd.portal.Bounds().Dy()
		cy := landTop - 2 - ph/2
		if sc := portalScale(t); sc > 0 {
			pw := wd.portal.Bounds().Dx()
			sw, sh := max(1, int(math.Round(float64(pw)*sc))), max(1, int(math.Round(float64(ph)*sc)))
			scaleBlit(buf, wd.portal, centerX-sw/2, cy-sh/2, sw, sh)
		}
		if top, show := fallTop(t, cy-ph/2, landTop); show {
			for _, l := range ls {
				r := l.Image.Bounds().Add(image.Pt(slotX+l.At.X, top+l.At.Y))
				draw.Draw(buf, r, l.Image, l.Image.Bounds().Min, draw.Over)
			}
		}
		draw.Draw(dst, dst.Rect, buf, image.Point{}, draw.Over)
	}
}

func portalScale(t time.Duration) float64 {
	switch {
	case t < portalOpen:
		x := float64(t) / float64(portalOpen)
		return 1 - (1-x)*(1-x)
	case t < portalShut:
		return 1
	case t < portalDur:
		x := float64(t-portalShut) / float64(portalDur-portalShut)
		return 1 - x*x
	}
	return 0
}

func fallTop(t time.Duration, startTop, landTop int) (int, bool) {
	switch {
	case t < fallStart:
		return 0, false
	case t >= fallEnd:
		return landTop, true
	}
	x := float64(t-fallStart) / float64(fallEnd-fallStart)
	return startTop + int(math.Round(float64(landTop-startTop)*x)), true
}

func scaleBlit(dst, src *image.NRGBA, dx, dy, dw, dh int) {
	sb := src.Bounds()
	for y := 0; y < dh; y++ {
		ty := dy + y
		if ty < 0 || ty >= dst.Rect.Dy() {
			continue
		}
		sy := sb.Min.Y + y*sb.Dy()/dh
		for x := 0; x < dw; x++ {
			sc := src.NRGBAAt(sb.Min.X+x*sb.Dx()/dw, sy)
			tx := dx + x
			if sc.A == 0 || tx < 0 || tx >= dst.Rect.Dx() {
				continue
			}
			if sc.A == 255 {
				dst.SetNRGBA(tx, ty, sc)
				continue
			}
			d := dst.NRGBAAt(tx, ty)
			ia := 255 - uint32(sc.A)
			dst.SetNRGBA(tx, ty, color.NRGBA{
				uint8((uint32(sc.R)*uint32(sc.A) + uint32(d.R)*ia) / 255),
				uint8((uint32(sc.G)*uint32(sc.A) + uint32(d.G)*ia) / 255),
				uint8((uint32(sc.B)*uint32(sc.A) + uint32(d.B)*ia) / 255),
				uint8(uint32(sc.A) + uint32(d.A)*ia/255),
			})
		}
	}
}

// snapActor : la pose reste figée jusqu'à hold, puis le bonhomme se désagrège (run.go : startDust).
func snapActor(body, emotion string, hold time.Duration, seed int64) actor {
	var s *snap.Snap
	return func(c *canvas, dst *image.NRGBA, i int, t time.Duration) {
		if t < hold {
			c.layers(dst, i, body, emotion, t)
			return
		}
		if s == nil {
			img, at := c.wd.poseImage(body, emotion, hold)
			s = snap.New(img, at, rand.New(rand.NewSource(seed)))
		}
		buf := image.NewNRGBA(dst.Rect)
		s.Draw(buf, image.Pt(c.slotX(i), c.ground), t-hold)
		draw.Draw(dst, dst.Rect, buf, image.Point{}, draw.Over)
	}
}

// poseImage : la pose à l'instant elapsed, aplatie en une image, et sa position par
// rapport au bord gauche du corps sur la ligne des pieds (run.go : poseImage).
func (wd *world) poseImage(body, emotion string, elapsed time.Duration) (*image.NRGBA, image.Point) {
	ls, err := wd.char.Layers(body, wd.char.At(body, elapsed), emotion)
	if err != nil {
		panic(err)
	}
	var r image.Rectangle
	for _, l := range ls {
		r = r.Union(l.Image.Bounds().Add(l.At))
	}
	img := image.NewNRGBA(r)
	for _, l := range ls {
		draw.Draw(img, l.Image.Bounds().Add(l.At), l.Image, image.Point{}, draw.Over)
	}
	return img, image.Pt(r.Min.X, r.Min.Y-ls[0].Image.Bounds().Dy())
}

// gearsActor : /resume. Le bonhomme reste en pose neutre et, à partir de start, deux
// engrenages tournent au-dessus de sa tête (run.go : gearLayer).
func gearsActor(start time.Duration) actor {
	return func(c *canvas, dst *image.NRGBA, i int, t time.Duration) {
		c.layers(dst, i, "normal", "neutral", t)
		an := c.wd.gears
		k, ok := an.Frame(t - start)
		if !ok {
			return
		}
		f := an.Frames[k]
		s := f.Rect.Size()
		center := c.slotX(i) + spriteW/2
		at := image.Pt(center-s.X/2, c.ground-(gearBase+s.Y))
		draw.Draw(dst, image.Rectangle{at, at.Add(s)}, f, f.Rect.Min, draw.Over)
	}
}

// burstActor : /clear. La pose tourne jusqu'à hold, puis le bonhomme éclate en pixels
// et se reconstitue (run.go : startBurst), puis reprend sa pose.
func burstActor(body, emotion string, hold time.Duration, seed int64) actor {
	var b *burst.Burst
	return func(c *canvas, dst *image.NRGBA, i int, t time.Duration) {
		if t < hold || t >= hold+burst.Duration {
			c.layers(dst, i, body, emotion, t)
			return
		}
		o := image.Pt(c.slotX(i), c.ground)
		if b == nil {
			img, at := c.wd.poseImage(body, emotion, hold)
			// comme dans l'app : la fenêtre, à 1 px du bord, jusqu'à la ligne des pieds
			limit := image.Rect(1-o.X, 1-o.Y, c.w-1-o.X, 0)
			b = burst.New(img, at, limit, rand.New(rand.NewSource(seed)))
		}
		buf := image.NewNRGBA(dst.Rect)
		b.Draw(buf, o, t-hold)
		draw.Draw(dst, dst.Rect, buf, image.Point{}, draw.Over)
	}
}

// ---------------------------------------------------------------------------
// Encodage

type clip struct {
	name  string
	scale int
	c     *canvas
	stp   time.Duration
	total time.Duration
	acts  []actor
	// remap : temps de la scène pour l'instant de lecture (pour accélérer un cycle) ; nil : identité
	remap func(time.Duration) time.Duration
}

func (cl *clip) render(t time.Duration) *image.NRGBA {
	img := cl.c.base()
	if cl.remap != nil {
		t = cl.remap(t)
	}
	for i, a := range cl.acts {
		a(cl.c, img, i, t)
	}
	if cl.c.bar != nil {
		draw.Draw(img, img.Rect, cl.c.bar, image.Point{}, draw.Over)
	}
	return img
}

// quantize ramène les images à 255 couleurs au plus (l'indice 0 est le « transparent »
// des images partielles) : exactes si possible ; sinon on retire des bits de poids
// faible jusqu'à ce que ça tienne (la poussière en vol fait varier les teintes).
func quantize(frames []*image.NRGBA) {
	seen := func() int {
		set := map[[3]uint8]bool{}
		for _, f := range frames {
			for i := 0; i < len(f.Pix); i += 4 {
				set[[3]uint8{f.Pix[i], f.Pix[i+1], f.Pix[i+2]}] = true
			}
		}
		return len(set)
	}
	for drop := 1; drop < 8 && seen() > 255; drop++ {
		for _, f := range frames {
			for i := 0; i < len(f.Pix); i += 4 {
				for k := 0; k < 3; k++ {
					f.Pix[i+k] &^= 1<<drop - 1
				}
			}
		}
	}
}
func (cl *clip) encode(path string) {
	// 1. échantillonner, en regroupant les images identiques consécutives
	var frames []*image.NRGBA
	var durs []time.Duration
	for t := time.Duration(0); t < cl.total; t += cl.stp {
		f := cl.render(t)
		if n := len(frames); n > 0 && imagesEqual(frames[n-1], f) {
			durs[n-1] += cl.stp
			continue
		}
		frames = append(frames, f)
		durs = append(durs, cl.stp)
	}
	quantize(frames)
	if *dump != "" { // vérification : une image PNG par image du GIF
		for n, f := range frames {
			big := image.NewNRGBA(image.Rect(0, 0, f.Rect.Dx()*cl.scale, f.Rect.Dy()*cl.scale))
			for y := 0; y < big.Rect.Dy(); y++ {
				for x := 0; x < big.Rect.Dx(); x++ {
					big.SetNRGBA(x, y, f.NRGBAAt(x/cl.scale, y/cl.scale))
				}
			}
			w, _ := os.Create(filepath.Join(*dump, fmt.Sprintf("%s_%03d.png", cl.name, n)))
			png.Encode(w, big)
			w.Close()
		}
	}
	// le regroupement peut être possible après quantification
	// 2. palette : indice 0 transparent, puis les couleurs
	pal := color.Palette{color.NRGBA{}}
	idx := map[color.NRGBA]uint8{}
	for _, f := range frames {
		for i := 0; i < len(f.Pix); i += 4 {
			c := color.NRGBA{f.Pix[i], f.Pix[i+1], f.Pix[i+2], 255}
			if _, ok := idx[c]; !ok {
				idx[c] = uint8(len(pal))
				pal = append(pal, c)
			}
		}
	}
	s := cl.scale
	b := frames[0].Rect
	out := &gif.GIF{LoopCount: 0, Config: image.Config{ColorModel: pal, Width: b.Dx() * s, Height: b.Dy() * s}, BackgroundIndex: 1}
	var prev *image.NRGBA
	for n, f := range frames {
		r := f.Rect // première image : tout
		if prev != nil {
			r = diffRect(prev, f)
			if r.Empty() {
				out.Delay[len(out.Delay)-1] += int(durs[n] / (10 * time.Millisecond))
				prev = f
				continue
			}
		}
		p := image.NewPaletted(image.Rect(r.Min.X*s, r.Min.Y*s, r.Max.X*s, r.Max.Y*s), pal)
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				i := f.PixOffset(x, y)
				c := uint8(0) // inchangé : transparent
				if prev == nil || !samePx(prev, f, x, y) {
					c = idx[color.NRGBA{f.Pix[i], f.Pix[i+1], f.Pix[i+2], 255}]
				}
				for yy := 0; yy < s; yy++ {
					for xx := 0; xx < s; xx++ {
						p.SetColorIndex(x*s+xx, y*s+yy, c)
					}
				}
			}
		}
		out.Image = append(out.Image, p)
		out.Delay = append(out.Delay, int(durs[n]/(10*time.Millisecond)))
		out.Disposal = append(out.Disposal, gif.DisposalNone)
		prev = f
	}
	file, err := os.Create(path)
	if err != nil {
		panic(err)
	}
	defer file.Close()
	if err := gif.EncodeAll(file, out); err != nil {
		panic(err)
	}
	st, _ := file.Stat()
	fmt.Printf("%-24s %4dx%-4d %3d images %2d couleurs %6.1f Ko\n", filepath.Base(path), b.Dx()*s, b.Dy()*s, len(out.Image), len(pal)-1, float64(st.Size())/1024)
}

func samePx(a, b *image.NRGBA, x, y int) bool {
	i, j := a.PixOffset(x, y), b.PixOffset(x, y)
	return a.Pix[i] == b.Pix[j] && a.Pix[i+1] == b.Pix[j+1] && a.Pix[i+2] == b.Pix[j+2]
}

func imagesEqual(a, b *image.NRGBA) bool { return string(a.Pix) == string(b.Pix) }

func diffRect(a, b *image.NRGBA) image.Rectangle {
	var r image.Rectangle
	for y := 0; y < a.Rect.Dy(); y++ {
		for x := 0; x < a.Rect.Dx(); x++ {
			if !samePx(a, b, x, y) {
				r = r.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return r
}

// ---------------------------------------------------------------------------

var dump = flag.String("dump", "", "dossier où écrire une image PNG par image de chaque GIF (vérification à l'œil)")

func main() {
	out := flag.String("out", filepath.Join("docs", "img"), "dossier de sortie")
	flag.Parse()
	if err := os.MkdirAll(*out, 0o755); err != nil {
		panic(err)
	}
	wd := load()
	one := wd.newCanvas(1)
	fmt.Printf("île : %d sections ; écart entre bonhommes : %d px d'art ; fenêtre d'un bonhomme : %dx%d px d'art\n",
		one.g.sections, wd.slot, one.w, one.h)

	single := func(name string, stp, total time.Duration, a actor) {
		(&clip{name: name, scale: 6, c: one, stp: stp, total: total, acts: []actor{a}}).encode(filepath.Join(*out, name+".gif"))
	}
	t0 := since(0)
	// une pose seule : des tours entiers du corps et de ses effets (clignement compris, voir loop)
	look := func(name, body, emotion string) {
		single(name, blinkStep, wd.loop(body, emotion), pose(body, emotion, t0))
	}
	look("normal", "normal", "neutral")
	look("content", "normal", "happy")
	look("triste", "normal", "sad")
	look("endormi", "sleeping", "sleeping")
	look("alert", "alert", "neutral")
	look("compacting", "compacting", "neutral")
	look("bench", "bench", "neutral")
	// le portail, puis un tour de respiration avant de reboucler
	single("portail", step, portalDur+wd.cycle("normal"), portalActor(0))

	// mining : le minage, puis la roche qui se fend en temps accéléré, explose et retombe
	miningClip(wd, one).encode(filepath.Join(*out, "mining.gif"))

	// désagrégation : figé 1 s, 2,5 s de poussière, puis l'île vide
	(&clip{name: "snap", scale: 6, c: one, stp: dustStep, total: 1200*time.Millisecond + snap.Duration + 900*time.Millisecond,
		acts: []actor{snapActor("normal", "neutral", 1200*time.Millisecond, 7)}}).encode(filepath.Join(*out, "snap.gif"))

	// /resume et /clear : sur une boucle de pose neutre (tours de respiration entiers,
	// un clignement), l'animation part après un temps de pose et finit avant la fin
	idle := wd.loop("normal", "neutral")
	relay := func(name string, stp, lead, dur time.Duration, a actor) {
		if lead+dur+300*time.Millisecond > idle {
			panic(fmt.Sprintf("%s : %v d'animation ne tiennent pas dans une boucle de %v", name, lead+dur, idle))
		}
		single(name, stp, idle, a)
	}
	relay("resume", gears.Step, 600*time.Millisecond, gears.Duration, gearsActor(600*time.Millisecond))
	relay("clear", dustStep, 1200*time.Millisecond, burst.Duration, burstActor("normal", "neutral", 1200*time.Millisecond, 7))

	// deux clawd, avec leurs sous-agents : l'un travaille (deux agents au travail, un muet), l'autre a fini (deux l'attendent)
	// (les particules flottent à des rythmes tirés au hasard : elles ne bouclent jamais juste)
	two := wd.newCanvas(2)
	(&clip{name: "sous-agents", scale: 6, c: two, stp: step, total: roundUp(6*time.Second, lcm(wd.cycle("mining"), wd.cycle("normal"))), acts: []actor{
		pose("mining", "neutral", t0, agent{"a1", session.AgentWorking}, agent{"a2", session.AgentWorking}, agent{"a3", session.AgentIdle}),
		pose("normal", "happy", since(300*time.Millisecond), agent{"a4", session.AgentThrottle}, agent{"a5", session.AgentThrottle}),
	}}).encode(filepath.Join(*out, "sous-agents.gif"))

	// la scène : cinq bonhommes, cinq états, une même île. Le ppcm de leurs cycles fait
	// des minutes : la boucle suit le dormeur (corps et bulle, 7,2 s) et le mineur ; le
	// panneau, le piston et le content ratent d'une frame au raccord.
	five := wd.newCanvas(5)
	(&clip{name: "scene", scale: 4, c: five, stp: step, total: lcm(wd.cycle("sleeping"), wd.cycle("mining")), acts: []actor{
		pose("mining", "neutral", t0, agent{"s1", session.AgentWorking}, agent{"s2", session.AgentWorking}),
		pose("alert", "neutral", since(150*time.Millisecond)),
		pose("compacting", "neutral", since(250*time.Millisecond)),
		pose("normal", "happy", since(400*time.Millisecond), agent{"s3", session.AgentThrottle}),
		pose("sleeping", "sleeping", since(1200*time.Millisecond)),
	}}).encode(filepath.Join(*out, "scene.gif"))

	// l'île cachée : la même vie, posée sur la barre des tâches
	(&clip{name: "sans-ile", scale: 4, c: wd.newBarCanvas(5), stp: step, total: lcm(wd.cycle("sleeping"), wd.cycle("mining")), acts: []actor{
		pose("normal", "happy", since(400*time.Millisecond)),
		pose("mining", "neutral", t0),
		pose("alert", "neutral", since(150*time.Millisecond)),
		pose("normal", "neutral", since(300*time.Millisecond)),
		pose("sleeping", "sleeping", since(1200*time.Millisecond)),
	}}).encode(filepath.Join(*out, "sans-ile.gif"))

	// les équipes (/peons:crew), sur une île où les bonhommes s'écartent un peu (l'écart des
	// équipes) : un clawd hors équipe, classique ; l'équipe or (le chef mine, casque de 3/4 ;
	// un ouvrier au repos tient sa pioche, l'autre brandit le panneau) ; l'équipe fer (le chef
	// dort, casque au sol ; un ouvrier mine, l'autre compacte). Même boucle que la scène.
	or, orChef := crew{team.Or, false}, crew{team.Or, true}
	fer, ferChef := crew{team.Fer, false}, crew{team.Fer, true}
	(&clip{name: "equipes", scale: 4, c: wd.newTeamCanvas(7), stp: step, total: lcm(wd.cycle("sleeping"), wd.cycle("mining")), acts: []actor{
		pose("normal", "happy", since(400*time.Millisecond)),
		crewPose("mining", "neutral", t0, orChef),
		crewPose("normal", "neutral", since(300*time.Millisecond), or),
		crewPose("alert", "neutral", since(150*time.Millisecond), or),
		crewPose("sleeping", "sleeping", since(1200*time.Millisecond), ferChef),
		crewPose("mining", "neutral", since(150*time.Millisecond), fer),
		crewPose("compacting", "neutral", since(250*time.Millisecond), fer),
	}}).encode(filepath.Join(*out, "equipes.gif"))

	// le recrutement : le chef travaille ; deux ouvriers tombent chacun d'un portail à sa
	// droite, prennent leur pioche, puis se mettent au travail
	worker := func(land, work time.Duration) actor {
		return arrive(land, seq(
			act{0, crewPose("normal", "neutral", t0, or)},
			act{work, crewPose("mining", "neutral", after(work), or)},
		))
	}
	(&clip{name: "recrutement", scale: 5, c: wd.newTeamCanvas(3), stp: step, total: 6600 * time.Millisecond, acts: []actor{
		crewPose("mining", "neutral", t0, orChef),
		worker(600*time.Millisecond, 2400*time.Millisecond),
		worker(1800*time.Millisecond, 1600*time.Millisecond),
	}}).encode(filepath.Join(*out, "recrutement.gif"))

	// les six matériaux, un mineur chacun, dans l'ordre (le diamant, couleur de la pioche
	// classique, n'est donné qu'en dernier)
	var miners []actor
	for k, col := range []team.Color{team.Bois, team.Cuivre, team.Fer, team.Or, team.Netherite, team.Diamant} {
		miners = append(miners, crewPose("mining", "neutral", since(time.Duration(k%2)*300*time.Millisecond), crew{col, false}))
	}
	(&clip{name: "materiaux", scale: 4, c: wd.newTeamCanvas(6), stp: step, total: wd.cycle("mining"), acts: miners}).encode(filepath.Join(*out, "materiaux.gif"))

	// quelques chapeaux (menu du clic droit), au repos, sauf le viking qui mine
	var hats []actor
	for k, id := range []string{"crown", "sombrero", "brain_slug", "viking", "top_hat", "propeller_cap", "jester"} {
		body := "normal"
		if id == "viking" {
			body = "mining"
		}
		hats = append(hats, hatPose(body, "neutral", since(time.Duration(k%3)*250*time.Millisecond), id))
	}
	(&clip{name: "chapeaux", scale: 4, c: wd.newTeamCanvas(7), stp: step, total: lcm(wd.cycle("mining"), wd.cycle("normal")), acts: hats}).encode(filepath.Join(*out, "chapeaux.gif"))
}

// miningClip : un cycle de la roche (une minute de minage, comprimée : 0,6 s par palier de fissure), puis l'explosion.
func miningClip(wd *world, one *canvas) *clip {
	rock := wd.char.FX["mining_rock"]
	var stages []time.Duration // début de chaque palier de la roche (fissures), puis de l'explosion
	var at, burst time.Duration
	for i := range rock.Frames {
		if rock.Hold[i] {
			burst = at
			break
		}
		stages = append(stages, at)
		at += rock.Times[i]
	}
	var cycle time.Duration
	for _, d := range rock.Times {
		cycle += d
	}
	const stay = 900 * time.Millisecond // durée montrée de chaque palier de fissure
	intro := time.Duration(len(stages)) * stay
	total := intro + (cycle - burst) + 600*time.Millisecond
	remap := func(t time.Duration) time.Duration {
		if t < intro {
			return stages[int(t/stay)] + t%stay
		}
		return burst + (t - intro)
	}
	return &clip{name: "mining", scale: 6, c: one, stp: step, total: total, remap: remap, acts: []actor{pose("mining", "neutral", since(0))}}
}
