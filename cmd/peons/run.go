package main

import (
	"flag"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/draw"
	"math"
	"math/bits"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"peons/assets"
	"peons/internal/avatar"
	"peons/internal/burst"
	"peons/internal/equip"
	"peons/internal/gears"
	"peons/internal/ipc"
	"peons/internal/mood"
	"peons/internal/prefs"
	"peons/internal/proc"
	"peons/internal/session"
	"peons/internal/snap"
	"peons/internal/team"
	"peons/internal/terrain"
	"peons/internal/transcript"
)

var opt struct {
	ui      int
	happy   time.Duration
	neutral time.Duration
	sad     time.Duration
	expire  time.Duration
	work    time.Duration
	secs    int
	tray    bool
	trace   bool
	stats   time.Duration
	demo    bool
	// background : lancé par le hook, pour suivre les sessions ; sans cela
	// (double-clic), les réglages s'ouvrent.
	background bool
	pin        string
	resume     bool   // démo : rejoue un /resume en boucle
	clear      bool   // démo : rejoue un /clear en boucle
	dx         int    // décalage horizontal de la fenêtre, pour montrer plusieurs copies côte à côte
	teams      bool   // démo : deux équipes et un clawd hors équipe
	team       string // -pin : le bonhomme est d'une équipe de cette couleur (or, fer…)
	chief      bool   // -pin -team : il en est le chef (casque)
	hat        string // -pin : le bonhomme porte ce chapeau (sombrero, couronne…)
	hats       bool   // démo : un clawd par chapeau
}

const (
	islandPad   = 4   // pixels d'art entre le bord de la fenêtre et ce qu'elle contient
	headroom    = 8   // au-dessus du corps, pour la bulle
	maxSections = 128 // sections centrales de l'île au plus : de quoi porter maxShown clawd, équipement compris (120 à 50)
	maxShown    = 50  // bonhommes affichés, un simple garde-fou : au-delà, les plus anciens cèdent la place
	topGap      = 30  // distance au haut de l'écran à la première utilisation

	// Échelle : pixels d'écran par pixel de sprite (1 = un pour un).
	defaultScale = 3
	minScale     = 1
	maxScale     = 8

	// Taille de l'étiquette de survol, indépendante de celle des clawd : multiple de
	// l'échelle de l'écran, par pas de tipStep (un quart).
	defaultTipSize = 1.0
	minTipSize     = 1.0
	maxTipSize     = 4.0
	tipStep        = 0.25

	// trimAfter : calme après lequel le tas est rendu au système d'exploitation.
	trimAfter = 20 * time.Second
	// settingsTick : la fenêtre de réglages ouverte se rafraîchit à cette cadence (durées).
	settingsTick = time.Second
	// dustFrame : cadence de la désagrégation d'un bonhomme qui s'en va.
	dustFrame = 40 * time.Millisecond

	// Apparition : un portail ovale s'ouvre et le clawd en tombe, tout droit, neutre.
	portalFrame = 40 * time.Millisecond
	portalDur   = 900 * time.Millisecond // durée totale de l'apparition
	portalOpen  = 280 * time.Millisecond // fin de l'ouverture du portail
	portalShut  = 680 * time.Millisecond // début de sa fermeture
	fallStart   = 200 * time.Millisecond // le clawd commence à tomber
	fallEnd     = 650 * time.Millisecond // il est posé
)

// view est un bonhomme à l'écran : sa session et ce qui est dessiné pour elle.
type view struct {
	sess      *session.Session
	look      mood.Look
	animStart time.Time   // démarrage de l'animation de l'aspect courant : sa seule horloge
	pose      avatar.Pose // frames à afficher maintenant

	drawn    bool // faux tant que rien n'a été dessiné pour cette vue
	drawLook mood.Look
	drawPose avatar.Pose

	// particles : les particules des sous-agents, au-dessus de la tête, recalculées
	// chaque frame (position + flottement) ; partSig détecte un changement à dessiner.
	particles []placed
	partSig   string

	// gears : l'instant où ses engrenages ont démarré (/resume : la nouvelle session
	// reprend ce bonhomme au lieu d'en faire naître un autre). Zéro : pas d'animation.
	// gearFrame : l'image à montrer maintenant, nil hors animation.
	gears     time.Time
	gearFrame *image.NRGBA

	// burst : l'explosion du /clear (le clawd éclate puis se reconstitue, même bonhomme,
	// même place), nil hors animation ; burstAt : où elle en est au dernier update.
	burst      *burst.Burst
	burstStart time.Time
	burstAt    time.Duration

	// dying : l'instant où sa session est partie. Figé dans sa dernière pose, il se
	// désagrège (dust) avant de quitter sa place. Zéro : il est là.
	dying   time.Time
	heir    *session.Session // la session qui lui succède dans le même processus (/resume, /clear) : elle prend sa place quand il a fini de se désagréger
	dust    *snap.Snap       // nil : rien à désagréger, il part aussitôt
	dustAt  time.Duration    // où en est la désagrégation, au dernier update
	dustBuf *image.NRGBA     // où elle est dessinée : la fenêtre, en pixels d'art

	// born : l'instant où sa session est apparue. Un portail s'ouvre et le clawd en
	// tombe, en position neutre, avant de prendre sa place. Zéro : il est installé.
	born   time.Time
	bornAt time.Duration // où en est l'apparition, au dernier update
}

type app struct {
	char      *avatar.Character
	agentFX   map[session.AgentKind]*image.NRGBA // sprites des particules de sous-agents
	agentMore *image.NRGBA                       // flèche à la place de la dernière quand ils n'ont plus de place
	portalFX  *image.NRGBA                       // texture du portail d'apparition
	gearFX    *gears.Animation                   // engrenages du /resume, chargés au premier usage (voir gearAnim)
	cfg       mood.Config
	ov        overlay          // la fenêtre transparente (superposée native)
	terr      *terrain.Terrain // les morceaux de l'île
	crowd     crowd            // l'écart entre les bonhommes et ce que chacun dessine
	rng       *rand.Rand
	picks     []int // variante de chaque section centrale : tirée une fois, pour que l'île ne change pas d'aspect quand elle grandit

	// teams : les équipes (chef + ouvriers) ; hors équipe, apparence classique. equip :
	// leur équipement (pioche, casque) et les chapeaux. Les bonhommes prennent l'écart de
	// l'équipement porté (crowds, voir syncCrowd : la pioche tenue dépasse à gauche).
	teams       *team.Registry
	equip       *equip.Set
	crowds      [4]crowd          // par crowdKey : rien, équipes, chapeaux, les deux
	teamSig     string            // dernier état des équipes dessiné et sauvé (voir syncTeams)
	teamSeen    map[string]bool   // membres vus vivants depuis le lancement
	teamsLoaded time.Time         // reprise de la sauvegarde : les membres (et chapeaux) jamais revus ont teamGrace
	teamsFile   string            // la sauvegarde des équipes ; vide : pas de sauvegarde (démo, tests)
	queries     chan query        // requêtes IPC (serveur MCP d'un chef), traitées par la boucle
	workerNames map[string]string // session → nom d'ouvrier (PEONS_TEAM), pour le chef

	// hats : le chapeau de chaque session (hats.go), choisi par le menu du clic droit.
	hats     map[string]string
	hatSeen  map[string]bool  // sessions à chapeau vues vivantes depuis le lancement
	hatSeq   map[string]int64 // rang de l'attribution du chapeau de chaque session (pickHat)
	hatNext  int64            // dernier rang donné
	hatsFile string           // la sauvegarde des chapeaux ; vide : pas de sauvegarde (démo, tests)
	menu     *ctxMenu         // le menu du clic droit ouvert, nil sinon (menu.go)
	menuWin  [2]menuWindow    // ses fenêtres : le menu et le sous-menu des chapeaux

	store    session.Store
	views    []*view
	events   chan session.Event
	selected string // session choisie par un clic ; vide : la plus récente
	prefs    prefs.Prefs
	set      *settings // fenêtre de réglages, nil quand elle est fermée
	tray     *tray     // l'icône de la zone de notification, nil sans elle

	n            int     // nombre d'emplacements pour lesquels la fenêtre est dimensionnée
	slotsX0      int     // abscisse (pixels d'art) du premier emplacement
	below        int     // pixels d'art sous la ligne des pieds
	W, H, ground int     // taille de la fenêtre et ligne des pieds, en pixels écran
	centerX, top int     // position : milieu du bord haut, pour grandir autour du même axe
	ui           int     // échelle des sprites, du socle d'herbe et de la fenêtre : scale, ou moins (voir fitScale)
	scale        int     // échelle voulue (réglages ou -ui) ; ui en descend quand la fenêtre déborderait de l'écran en largeur
	tipSize      float64 // taille de l'étiquette de survol (1 à maxTipSize, par tipStep), à part de ui
	shown        bool
	appeared     bool // vrai après le premier peuplement : les clawd suivants arrivent par un portail
	drag         struct {
		on, moved bool
		win       image.Point // position de la fenêtre au début du glissement
		mouse     [2]float32  // position globale de la souris au début
	}

	dirty   bool
	tip     tooltip   // l'étiquette de survol
	tipView *view     // le bonhomme pointé, nil si l'étiquette est cachée
	tipAt   time.Time // prochain rafraîchissement de l'étiquette (durées)
	// clickAt : un clic simple attend jusque-là d'être sûr que ce n'est pas un double-clic
	// (zéro : rien en attente) ; clickPt : où, dans la fenêtre.
	clickAt time.Time
	clickPt [2]float32
	renders int
	start   time.Time
}

var (
	quit atomic.Bool
	// pendingActions : ce que les fenêtres et le menu de l'icône ont demandé, lu par
	// la boucle (leurs procédures ne font que le noter, voir wake).
	pendingActions atomic.Uint32
)

const (
	actOpenSettings  = 1 << iota // ouvrir les réglages
	actToggleAlways              // basculer « toujours afficher »
	actCloseSettings             // fermer les réglages
	actVisitor                   // démo : faire venir un clawd par un portail
)

func runApp() {
	defer logPanic()
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	fs.IntVar(&opt.ui, "ui", defaultScale, "échelle des sprites : pixels d'écran par pixel de sprite (prime sur les réglages, pour ce lancement)")
	fs.DurationVar(&opt.happy, "happy", mood.DefaultConfig.HappyFor, "durée neutre/content avant de passer triste (prime sur les réglages, pour ce lancement)")
	fs.DurationVar(&opt.neutral, "neutral", mood.DefaultConfig.NeutralFor, "durée neutre, entre content et triste (prime sur les réglages, pour ce lancement)")
	fs.DurationVar(&opt.sad, "sad", mood.DefaultConfig.SadFor, "durée triste avant de s'endormir (prime sur les réglages, pour ce lancement)")
	fs.DurationVar(&opt.expire, "expire", session.ExpireAfter, "silence après lequel une session est oubliée et son clawd s'en va (prime sur les réglages, pour ce lancement)")
	fs.DurationVar(&opt.work, "work", 3*time.Second, "démo : durée du « travail » après un clic gauche")
	fs.IntVar(&opt.secs, "secs", 0, "quitter après N secondes")
	fs.BoolVar(&opt.tray, "tray", true, "icône de zone de notification")
	fs.BoolVar(&opt.trace, "trace", false, "affiche chaque changement d'aspect (garde la console)")
	fs.DurationVar(&opt.stats, "stats", 0, "diagnostic : écrit dans le journal l'état de la mémoire Go à cette cadence (0 : jamais)")
	fs.IntVar(&opt.dx, "dx", 0, "décale la fenêtre de N pixels vers la droite (négatif : la gauche), pour montrer plusieurs copies côte à côte")
	fs.StringVar(&opt.pin, "pin", "", "montre un seul bonhomme figé dans ce corps (normal, alert, sleeping, bench, mining, compacting), pour vérifier les sprites ; implique -demo")
	fs.BoolVar(&opt.resume, "resume", false, "un seul bonhomme qui rejoue un /resume en boucle, pour voir les engrenages ; implique -demo")
	fs.BoolVar(&opt.clear, "clear", false, "un seul bonhomme qui rejoue un /clear en boucle, pour voir l'explosion ; implique -demo")
	fs.BoolVar(&opt.demo, "demo", false, "quatre bonhommes de démonstration, avec des sous-agents (clic gauche : travaille, clic droit : son menu, clic du milieu : s'en va ; menu de l'icône : faire venir un clawd) ; n'écoute pas les hooks")
	fs.BoolVar(&opt.teams, "teams", false, "démo : deux équipes (un chef et ses ouvriers, au matériau de l'équipe) et un clawd hors équipe ; implique -demo")
	fs.StringVar(&opt.team, "team", "", "avec -pin : le bonhomme est d'une équipe de cette couleur (bois, cuivre, fer, or, netherite, diamant)")
	fs.BoolVar(&opt.chief, "chief", false, "avec -pin -team : il en est le chef (casque)")
	fs.StringVar(&opt.hat, "hat", "", "avec -pin : le bonhomme porte ce chapeau (le nom de son dossier dans assets/hats : sombrero, couronne…)")
	fs.BoolVar(&opt.hats, "hats", false, "démo : un clawd par chapeau, dans des poses variées (repos, minage, attente, compactage) ; implique -demo")
	fs.BoolVar(&opt.background, "background", false, "lancé par le hook : n'ouvre pas la fenêtre de réglages")
	fs.Parse(os.Args[1:])
	for _, d := range []*time.Duration{&opt.happy, &opt.neutral, &opt.sad, &opt.expire} {
		if *d < 0 { // -happy -1s… : « toujours » (ou « jamais » pour -expire)
			*d = mood.Forever
		}
	}
	explicit := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { explicit[f.Name] = true })

	char, err := avatar.Load(assets.FS, "characters/clawd")
	if err != nil {
		fail(fmt.Errorf("chargement : %w", err))
	}
	agentFX, agentMore, err := loadAgentFX()
	if err != nil {
		fail(fmt.Errorf("chargement des particules d'agents : %w", err))
	}
	// portail d'apparition : optionnel (sans lui, le clawd apparaît sans animation)
	portalFX, _ := avatar.LoadImage(assets.FS, avatar.FXDir+"/portal.png")
	terr, err := terrain.Load(assets.FS, "terrain")
	if err != nil {
		fail(fmt.Errorf("chargement du terrain : %w", err))
	}
	kit, err := equip.Load(assets.FS, char)
	if err != nil {
		fail(fmt.Errorf("chargement de l'équipement d'équipe : %w", err))
	}
	a := &app{
		terr:      terr,
		crowd:     crowdOf(char),
		crowds:    crowdsOf(char, kit),
		teams:     team.New(nil),
		equip:     kit,
		rng:       rand.New(rand.NewSource(time.Now().UnixNano())),
		char:      char,
		agentFX:   agentFX,
		agentMore: agentMore,
		portalFX:  portalFX,
		cfg:       mood.Config{HappyFor: opt.happy, NeutralFor: opt.neutral, SadFor: opt.sad, SleepFor: mood.DefaultConfig.SleepFor, BenchFor: mood.DefaultConfig.BenchFor},
		events:    make(chan session.Event, 256),
		queries:   make(chan query, 16),
		start:     time.Now(),
	}
	a.prefs, _ = prefs.Load()
	a.applyPickaxe()
	transcript.SetOverrides(a.prefs.ContextWindows)
	transcript.SetHidden(a.prefs.HiddenModels)
	if m := a.prefs.HappyMin; m != 0 && !explicit["happy"] {
		a.cfg.HappyFor = fromPref(m)
	}
	if m := a.prefs.NeutralMin; m != 0 && !explicit["neutral"] {
		a.cfg.NeutralFor = fromPref(m)
	}
	if m := a.prefs.SadMin; m != 0 && !explicit["sad"] {
		a.cfg.SadFor = fromPref(m)
	}
	a.store.Expire = opt.expire
	if m := a.prefs.ExpireMin; m != 0 && !explicit["expire"] {
		a.store.Expire = fromPref(m)
	}
	a.scale = clampScale(opt.ui)
	if s := a.prefs.Scale; s > 0 && !explicit["ui"] {
		a.scale = clampScale(s)
	}
	a.ui = a.scale // resize la réduit si la fenêtre ne tient pas dans l'écran
	tip := a.prefs.TipSize
	if tip == 0 {
		tip = float64(a.prefs.TipScale) // réglée avant les demi-pas
	}
	a.tipSize = clampTipSize(tip)
	guiErrors = !opt.trace
	if opt.pin != "" || opt.resume || opt.clear || opt.teams || opt.hats {
		opt.demo = true
	}
	if opt.hats || opt.hat != "" { // vérifier les chapeaux, même désactivés (hatsEnabled)
		hatsEnabled = true
	}
	if !opt.demo && ipc.Running() {
		// une instance tourne déjà : un second lancement à la main rouvre ses réglages
		if !opt.background {
			ipc.SendOpenSettings()
		}
		return
	}
	if legacyHook() != "" {
		showNotice(legacyHookNotice)
	}
	if !opt.trace {
		freeConsole()
	}

	setDPIAware()
	if err := createMainWindow(); err != nil {
		fail(err)
	}
	defer destroyMainWindow()
	uiApp = a
	a.ov, err = newOverlay(a)
	if err != nil {
		fail(err)
	}
	a.ov.SetTopmost(!a.prefs.NotOnTop)
	a.tip = newTooltip(a)
	a.centerX, a.top = initialPosition(a.prefs)
	a.centerX += opt.dx
	if opt.trace {
		fmt.Printf("overlay : %T, échelle d'affichage %.2f\n", a.ov, a.ov.DisplayScale())
	}

	if !opt.demo {
		a.teamsFile = teamsPath() // les équipes et les chapeaux du lancement précédent
		a.loadTeams(time.Now())
		a.hatsFile = hatsPath()
		a.loadHats()
		// après la fenêtre principale : un événement qui arrive tout de suite réveille la boucle
		srv, err := ipc.ListenWith(a.post, a.answer)
		if err != nil {
			if err == ipc.ErrRunning { // deux lancements simultanés : le second s'efface
				if !opt.background {
					ipc.SendOpenSettings()
				}
				return
			}
			fail(err)
		}
		defer srv.Close()
	}
	if opt.tray {
		a.tray = a.newTray()
	}
	if opt.demo {
		a.store.KeepUnused = true // « démarrage » et -pin n'ont jamais de prompt
		a.seedDemo(time.Now())
	}
	a.resize(a.slots()) // « toujours afficher » : la fenêtre est là dès le départ
	if !opt.background && !opt.demo {
		// lancé à la main (double-clic) : sans session, l'overlay est caché, et
		// l'utilisateur ne verrait rien. Les réglages portent le bouton qui branche le hook.
		a.openSettings()
	}
	// le décodage des PNG a laissé des déchets : on les rend avant de dormir
	runtime.GC()
	debug.FreeOSMemory()

	a.loop()
	a.closeSettings()
	removeDemoJournals()
	for _, w := range a.menuWin {
		if w != nil {
			w.Destroy()
		}
	}
	a.tip.Destroy()
	a.ov.Destroy()
	if a.tray != nil {
		a.tray.Destroy()
	}
	if opt.trace {
		fmt.Printf("rendus: %d\n", a.renders)
	}
}

// post est appelé par le serveur IPC : il confie l'événement à la boucle
// d'affichage, seule à toucher aux sessions, et la réveille.
func (a *app) post(ev session.Event) {
	if ev.Name == ipc.OpenSettings { // contrôle, pas un événement de session
		pendingActions.Or(actOpenSettings)
		wake()
		return
	}
	select {
	case a.events <- ev:
		wake()
	case <-time.After(200 * time.Millisecond):
		// la boucle ne répond plus : mieux vaut perdre l'événement que s'empiler
	}
}

// initialPosition reprend la dernière position choisie, si elle est encore sur
// un écran, sinon le haut du milieu de l'écran principal.
func initialPosition(p prefs.Prefs) (centerX, top int) {
	if p.Placed {
		if monitorFromPoint(image.Pt(p.CenterX, p.Top), monitorNull) != 0 { // toujours sur un écran
			return p.CenterX, p.Top
		}
	}
	if b, _, ok := monitorBounds(monitorFromPoint(image.Point{}, monitorPrimary)); ok {
		return b.Min.X + b.Dx()/2, b.Min.Y + topGap
	}
	return 640, topGap
}

func (a *app) savePrefs() { prefs.Save(a.prefs) }

func (a *app) setHappy(d time.Duration) {
	a.cfg.HappyFor, a.prefs.HappyMin = d, toPref(d)
	a.savePrefs()
}

// toPref : une durée de réglage telle que prefs.json la garde, en minutes ; 0 y veut dire
// « valeur par défaut », d'où prefs.Zero pour une vraie durée nulle (phase sautée) et
// prefs.Forever pour mood.Forever (« toujours », « jamais »).
func toPref(d time.Duration) int {
	switch {
	case d >= mood.Forever:
		return prefs.Forever
	case d < time.Minute:
		return prefs.Zero
	}
	return int(d / time.Minute)
}

// fromPref : l'inverse de toPref (m non nul).
func fromPref(m int) time.Duration {
	switch {
	case m == prefs.Forever:
		return mood.Forever
	case m < 0: // prefs.Zero, ou une valeur négative retouchée à la main
		return 0
	}
	return time.Duration(m) * time.Minute
}

func clampScale(s int) int { return max(minScale, min(maxScale, s)) }

// setScale change la taille voulue des clawd : le socle d'herbe et la fenêtre suivent,
// autour du même axe, à cette échelle ou moins si la fenêtre ne tient pas dans l'écran.
func (a *app) setScale(s int) {
	s = clampScale(s)
	if s == a.scale {
		return
	}
	a.scale, a.prefs.Scale = s, s
	a.savePrefs()
	a.n = -1 // force la reconstruction de la fenêtre, de l'îlot et de la forme
	a.resize(a.slots())
}

// clampTipSize borne la taille de l'étiquette et la cale sur un pas (un prefs.json
// retouché à la main peut dire 1.3) ; 0 (jamais réglée) donne le défaut.
func clampTipSize(s float64) float64 {
	if s == 0 {
		s = defaultTipSize
	}
	s = math.Round(s/tipStep) * tipStep
	return max(minTipSize, min(maxTipSize, s))
}

// setTipSize change la taille de l'étiquette de survol, sans toucher à l'overlay.
func (a *app) setTipSize(s float64) {
	s = clampTipSize(s)
	if s == a.tipSize {
		return
	}
	a.tipSize, a.prefs.TipSize, a.prefs.TipScale = s, s, 0
	a.savePrefs()
}

// fmtTipSize : « 1× », « 1,5× », « 1,25× ».
func fmtTipSize(s float64) string {
	return strings.Replace(strconv.FormatFloat(s, 'f', -1, 64), ".", ",", 1) + "×"
}

func (a *app) setNeutral(d time.Duration) {
	a.cfg.NeutralFor, a.prefs.NeutralMin = d, toPref(d)
	a.savePrefs()
}

func (a *app) setSad(d time.Duration) {
	a.cfg.SadFor, a.prefs.SadMin = d, toPref(d)
	a.savePrefs()
}

// setExpire change le silence après lequel une session est oubliée ; il compte aussitôt
// (un délai raccourci peut faire partir des clawd au prochain passage de la boucle).
func (a *app) setExpire(d time.Duration) {
	a.store.Expire, a.prefs.ExpireMin = d, toPref(d)
	a.savePrefs()
}

// setAlways règle l'affichage de l'îlot même sans session.
func (a *app) setAlways(on bool) {
	a.prefs.AlwaysShow = on
	a.savePrefs()
	a.resize(a.slots())
	a.dirty = true
}

// setOnTop garde, ou non, les bonhommes au-dessus de toutes les autres fenêtres.
func (a *app) setOnTop(on bool) {
	a.prefs.NotOnTop = !on
	a.savePrefs()
	a.ov.SetTopmost(on)
}

func (a *app) loop() {
	var deadline, nextStats, trimAt time.Time
	if opt.secs > 0 {
		deadline = a.start.Add(time.Duration(opt.secs) * time.Second)
	}
	for {
		now := time.Now()
		if quit.Load() || !deadline.IsZero() && !now.Before(deadline) {
			return
		}
		a.runActions()
		a.drainPointers()
		a.drainMenuInput(now)
		if a.drain(now) {
			trimAt = now.Add(trimAfter)
		}
		a.drainQueries(now)
		if !trimAt.IsZero() && !now.Before(trimAt) {
			// une rafale d'événements a gonflé le tas : on le rend au système
			trimAt = time.Time{}
			debug.FreeOSMemory()
		}
		next := a.update(now)
		var tipWake time.Time // l'étiquette visible se rafraîchit chaque seconde
		if a.tipView != nil {
			if !now.Before(a.tipAt) {
				a.refreshTip(now)
			}
			if a.tipView != nil {
				tipWake = a.tipAt
			}
		}
		menuWake := a.tickMenu(now)      // menu ouvert : où est la souris ?
		clickWake := a.pendingClick(now) // un clic simple attend le délai du double-clic
		for _, t := range []time.Time{deadline, nextStats, trimAt, tipWake, menuWake, clickWake} {
			if !t.IsZero() && (next.IsZero() || t.Before(next)) {
				next = t
			}
		}
		if opt.stats > 0 && !now.Before(nextStats) {
			nextStats = now.Add(opt.stats)
			logMemory(len(a.store.Sessions()), len(a.views))
		}
		if a.dirty && a.n > 0 {
			a.render()
		}
		a.dirty = false
		if a.set != nil {
			a.set.draw(now)
			if t := now.Add(settingsTick); next.IsZero() || t.Before(next) {
				next = t
			}
		}

		wait := time.Duration(-1) // rien n'est programmé : on dort jusqu'à un message, sans CPU
		if !next.IsZero() {
			wait = max(0, time.Until(next))
		}
		if waitMessages(wait) {
			return
		}
	}
}

// runActions applique ce que les fenêtres et le menu de l'icône ont demandé (leurs
// procédures ne font que le noter : elles tournent au milieu de la pompe de messages).
func (a *app) runActions() {
	act := pendingActions.Swap(0)
	if act&actOpenSettings != 0 {
		a.openSettings()
	}
	if act&actToggleAlways != 0 {
		a.setAlways(!a.prefs.AlwaysShow)
	}
	if act&actCloseSettings != 0 {
		a.closeSettings()
		debug.FreeOSMemory() // la fenêtre libérée, les déchets de son image aussi
	}
	if act&actVisitor != 0 && opt.demo {
		a.demoVisitor()
	}
}

// drain applique les événements des hooks arrivés depuis le dernier passage et
// dit s'il y en avait.
func (a *app) drain(now time.Time) (any bool) {
	for {
		select {
		case ev := <-a.events:
			a.store.Apply(ev, now)
			a.joinFromEvent(ev)
			any = true
		default:
			return any
		}
	}
}

// update retire les sessions parties, résout l'aspect de chaque bonhomme et
// renvoie le prochain réveil nécessaire (zéro : aucun).
func (a *app) update(now time.Time) (next time.Time) {
	upd := func(t time.Time) {
		if !t.IsZero() && (next.IsZero() || t.Before(next)) {
			next = t
		}
	}
	a.store.Prune(now, proc.Alive)
	a.sync(now)
	a.appeared = true // le peuplement initial est passé : les suivants arrivent par un portail
	for i, v := range a.views {
		if !v.dying.IsZero() { // il se désagrège : une image par dustFrame, jusqu'au bout (sync le retire)
			v.dustAt = now.Sub(v.dying)
			a.dirty = true
			wake := now.Add(dustFrame) // pas « next » : c'est le résultat de update
			if end := v.dying.Add(snap.Duration); end.Before(wake) {
				wake = end
			}
			upd(wake)
			continue
		}
		if !v.born.IsZero() { // il arrive : portail + chute, en position neutre
			v.bornAt = now.Sub(v.born)
			if v.bornAt < portalDur {
				a.dirty = true
				wake := now.Add(portalFrame)
				if end := v.born.Add(portalDur); end.Before(wake) {
					wake = end
				}
				upd(wake)
				continue
			}
			v.born, v.bornAt = time.Time{}, 0 // apparition finie : vue normale désormais
		}
		state := v.sess.Snapshot(now)
		look := a.cfg.Resolve(state, now)
		if opt.pin != "" { // vérification des sprites : un aspect fixe, sans fin
			look = mood.Look{Body: mood.Body(opt.pin), Emotion: mood.Neutral}
			if look.Body == mood.BodySleeping {
				look.Emotion = mood.Sleeping
			}
		}
		if look != v.look || v.animStart.IsZero() {
			if opt.trace {
				fmt.Printf("%6.1fs  %-14s %s/%s\n", now.Sub(a.start).Seconds(), v.sess.Project, look.Body, look.Emotion)
			}
			v.look, v.animStart = look, now
		}
		// chaque animation (corps, bulle…) suit sa propre période, lue dans le manifest
		elapsed := now.Sub(v.animStart)
		v.pose = a.char.At(string(look.Body), elapsed)
		if d := a.char.NextChange(string(look.Body), elapsed); d > 0 {
			upd(now.Add(d))
		}
		// clignement des yeux (au repos) : son propre rythme, décalé d'un bonhomme à l'autre
		var left time.Duration
		v.pose.Blink, left = a.char.Blinking(string(look.Body), string(look.Emotion), elapsed, blinkSeed(v.sess.ID))
		if left > 0 {
			upd(now.Add(left))
		}
		if opt.pin == "" {
			upd(a.cfg.NextChange(state, now))
		}
		// particules des sous-agents, au-dessus de la tête (une par agent vivant)
		var states []session.AgentState
		if opt.pin == "" {
			states = v.sess.AgentStates(now, state.Activity == mood.Idle)
			if state.Waiting { // l'attente finit quand le dernier agent expire, sans événement
				upd(v.sess.NextAgentExpiry(now))
			}
		}
		if flip := a.layoutAgents(i, v, states, now); !flip.IsZero() {
			upd(flip)
		}
		if flip := a.stepGears(v, now); !flip.IsZero() {
			upd(flip)
		}
		if flip := a.stepBurst(v, now); !flip.IsZero() {
			upd(flip)
		}
		if sig := particlesSig(v.particles); sig != v.partSig {
			a.dirty = true
			v.partSig = sig
		}
		if !v.drawn || v.look != v.drawLook || v.pose.Body != v.drawPose.Body || v.pose.Blink != v.drawPose.Blink || !slices.Equal(v.pose.FX, v.drawPose.FX) {
			a.dirty = true
		}
	}
	upd(a.store.NextCheck(now))
	return next
}

// slots : nombre d'emplacements voulus. Sans session, rien ; ou un îlot vide si
// l'utilisateur demande de toujours afficher (sans île, il n'y aurait rien à voir).
func (a *app) slots() int {
	if n := len(a.views); n > 0 {
		return n
	}
	if a.prefs.AlwaysShow && !a.prefs.HideIsland {
		return 1
	}
	return 0
}

// sync aligne les vues sur les sessions du Store (les maxShown plus récentes) et
// redimensionne la fenêtre quand leur nombre change. Un bonhomme dont la session
// part (ou qui cède sa place à une plus récente) se désagrège d'abord, à sa place :
// il ne la quitte, et les autres ne se resserrent, qu'une fois la désagrégation finie.
func (a *app) sync(now time.Time) {
	all := a.store.Visible(now)
	all = all[max(0, len(all)-maxShown):]
	a.handoff(all, now)
	defer a.syncTeams(now) // après les départs : leur désagrégation garde leur équipement
	// les vraies nouvelles venues (ni /resume ni /clear) : le chapeau automatique, dans
	// l'ordre d'arrivée, une fois les vues à jour
	var arrived []string
	defer func() {
		for _, id := range arrived {
			a.autoHat(id)
		}
	}()
	here := func(v *view) bool { return v.dying.IsZero() }
	if len(all) == len(a.views) && !slices.ContainsFunc(a.views, func(v *view) bool { return !here(v) || !slices.Contains(all, v.sess) }) {
		return
	}
	var views []*view
	for _, v := range a.views {
		switch {
		case !here(v) && now.Sub(v.dying) >= snap.Duration: // désagrégé : il quitte sa place
			if v.heir != nil && slices.Contains(all, v.heir) { // son successeur la reprend : l'île ne bouge pas
				views = append(views, a.arrival(v.heir, now))
			}
		case here(v) && !slices.Contains(all, v.sess):
			a.startDust(v, now)
			views = append(views, v)
		default:
			views = append(views, v)
		}
	}
	for _, s := range all { // les nouvelles sessions, à la suite (le Store les range par arrivée)
		if slices.ContainsFunc(views, func(v *view) bool { return here(v) && v.sess == s || v.heir == s }) {
			continue
		}
		// la suite d'une session qui s'en va (/resume, /clear) attend qu'elle ait fini de
		// se désagréger pour prendre sa place, au lieu d'en ouvrir une autre
		if i := slices.IndexFunc(views, func(v *view) bool { return !here(v) && v.heir == nil && v.sess.SameProcess(s) }); i >= 0 {
			views[i].heir = s
			if a.teams != nil { // l'héritier reprendra aussi sa place dans l'équipe
				a.teams.Relay(views[i].sess.ID, s.ID)
			}
			a.relayHat(views[i].sess.ID, s.ID) // et son chapeau
			continue
		}
		views = append(views, a.arrival(s, now))
		arrived = append(arrived, s.ID)
	}
	if slices.Equal(views, a.views) {
		return
	}
	clear(a.views) // les vues retirées ne retiennent plus leur session
	a.views = views
	a.dirty = true
	a.resize(a.slots())
}

// syncTeams tient l'île à jour des équipes : les sessions parties quittent la leur une
// fois leur bonhomme désagrégé (une équipe vit jusqu'à son dernier membre ; entre-temps,
// un héritier du même processus peut encore la reprendre), chaque équipe forme un bloc
// (le chef puis ses ouvriers à sa droite), et tant qu'une équipe existe les bonhommes
// s'écartent juste assez pour que l'équipement ne touche pas le voisin.
func (a *app) syncTeams(now time.Time) {
	alive := make(map[string]bool, len(a.store.Sessions())+len(a.views))
	for _, s := range a.store.Sessions() {
		alive[s.ID] = true
	}
	for _, v := range a.views { // y compris ceux qui se désagrègent
		alive[v.sess.ID] = true
	}
	a.forgetHats(now, alive) // les chapeaux suivent la même règle que les membres
	if a.teams == nil {
		a.syncCrowd()
		return
	}
	if a.teamSeen == nil {
		a.teamSeen = map[string]bool{}
	}
	for _, t := range slices.Clone(a.teams.Teams()) {
		for _, id := range append([]string{t.Chief}, t.Members...) {
			switch {
			case id == "":
			case alive[id]:
				a.teamSeen[id] = true
			case a.teamSeen[id] || now.Sub(a.teamsLoaded) >= a.teamGrace():
				// parti, ou restauré et jamais revu : sa session ne reviendra pas
				a.teams.Leave(id)
				delete(a.teamSeen, id)
			}
		}
	}
	if o := a.teamOrder(a.views); !slices.Equal(o, a.views) {
		a.views = o
		a.dirty = true
	}
	a.syncCrowd()
	if sig := teamsSig(a.teams); sig != a.teamSig {
		a.teamSig = sig
		a.dirty = true
		a.saveTeams()
	}
}

// teamOrder range les vues selon les équipes (team.Registry.Order) ; les autres gardent
// leur ordre.
func (a *app) teamOrder(views []*view) []*view {
	if a.teams == nil || len(a.teams.Teams()) == 0 {
		return views
	}
	ids := make([]string, len(views))
	byID := make(map[string]*view, len(views))
	for i, v := range views {
		ids[i] = v.sess.ID
		byID[v.sess.ID] = v
	}
	if len(byID) != len(views) { // deux vues pour une session : on ne touche à rien
		return views
	}
	order := a.teams.Order(ids)
	out := make([]*view, len(order))
	for i, id := range order {
		out[i] = byID[id]
	}
	return out
}

// teamsSig résume les équipes (membres, rôles, couleurs) : un changement se redessine.
func teamsSig(r *team.Registry) string {
	var b strings.Builder
	for _, t := range r.Teams() {
		fmt.Fprintf(&b, "%s:%d:%s:%s;", t.ID, t.Color, t.Chief, strings.Join(t.Members, ","))
	}
	return b.String()
}

// dress donne les calques de la pose du bonhomme, habillés s'il est d'une équipe ou porte
// un chapeau, et l'indice du premier effet (les particules des sous-agents s'intercalent
// là, devant le chapeau).
func (a *app) dress(v *view) ([]avatar.Sprite, int, error) {
	body := string(v.look.Body)
	ls, err := a.char.Layers(body, v.pose, string(v.look.Emotion))
	if err != nil {
		return nil, 0, err
	}
	if a.equip != nil {
		out, fx := a.equip.Dress(body, v.pose.Body, ls, a.outfit(v.sess.ID))
		return out, fx, nil
	}
	return ls, len(ls) - len(a.char.Bodies[body].FX), nil
}

// handoff : une session ouverte par /resume prolonge celle d'avant. Son bonhomme reste
// là, sans désagrégation ni portail : il passe à la nouvelle session et deux engrenages
// tournent au-dessus de sa tête, le temps que le contexte se recharge.
func (a *app) handoff(all []*session.Session, now time.Time) {
	for _, s := range all {
		prev, kind := s.TakeRelay()
		if prev == nil {
			continue
		}
		i := slices.IndexFunc(a.views, func(v *view) bool { return v.dying.IsZero() && v.sess == prev })
		if i < 0 { // l'ancien n'était pas (ou plus) affiché : la nouvelle arrive comme n'importe laquelle
			continue
		}
		if a.selected == prev.ID {
			a.selected = s.ID
		}
		if a.teams != nil { // même processus : il garde sa place et son rôle dans l'équipe
			a.teams.Relay(prev.ID, s.ID)
		}
		a.relayHat(prev.ID, s.ID) // et son chapeau
		v := a.views[i]
		v.sess = s
		v.gears, v.gearFrame, v.burst = time.Time{}, nil, nil // une animation en cours cède la place
		switch kind {
		case session.RelayClear:
			a.startBurst(i, v, now)
		default:
			v.gears = now
		}
		a.dirty = true
	}
}

// startBurst fige le bonhomme i dans sa pose et prépare son explosion.
func (a *app) startBurst(i int, v *view, now time.Time) {
	img, at, ok := a.poseImage(v)
	if !ok { // jamais résolu, donc jamais dessiné : rien à faire éclater
		return
	}
	if a.tipView == v {
		a.hideTip()
	}
	// ce qui reste visible : la fenêtre, jusqu'à la ligne des pieds (en dessous, l'île)
	o := a.dustOrigin(i)
	limit := image.Rect(1-o.X, 1-o.Y, a.W/a.ui-1-o.X, 0)
	v.burst, v.burstStart, v.burstAt = burst.New(img, at, limit, a.rng), now, 0
}

// stepBurst avance l'explosion du bonhomme v et renvoie l'instant de sa prochaine image
// (zéro s'il n'y en a pas). À la fin le bonhomme reprend son dessin normal, qui est
// celui qu'il vient de reconstituer.
func (a *app) stepBurst(v *view, now time.Time) time.Time {
	if v.burst == nil {
		return time.Time{}
	}
	if v.burstAt = now.Sub(v.burstStart); v.burstAt >= burst.Duration {
		v.burst, v.burstAt = nil, 0
		a.dirty = true
		return time.Time{}
	}
	a.dirty = true
	return now.Add(dustFrame)
}

// burstLayer : l'explosion du bonhomme i à l'instant du dernier update, dessinée dans
// une image de la taille de la fenêtre (pixels d'art), refaite à chaque image.
func (a *app) burstLayer(i int, v *view) []placed {
	w, h := a.W/a.ui, a.H/a.ui
	if v.dustBuf == nil || v.dustBuf.Rect.Dx() != w || v.dustBuf.Rect.Dy() != h {
		v.dustBuf = image.NewNRGBA(image.Rect(0, 0, w, h))
	}
	clear(v.dustBuf.Pix)
	v.burst.Draw(v.dustBuf, a.dustOrigin(i), v.burstAt)
	return []placed{{img: v.dustBuf, transient: true}}
}

// gearAnim charge les images des engrenages à la première demande : tant qu'aucun
// /resume n'a lieu, ils ne coûtent rien. Elles sont embarquées (le test des assets
// garantit qu'elles se chargent) ; à tout hasard, sans elles l'animation est vide.
func (a *app) gearAnim() *gears.Animation {
	if a.gearFX == nil {
		var err error
		if a.gearFX, err = gears.Load(assets.FS); err != nil {
			a.gearFX = &gears.Animation{}
		}
	}
	return a.gearFX
}

// stepGears avance l'animation d'engrenages du bonhomme v et renvoie l'instant de sa
// prochaine image (zéro s'il n'y en a pas). Elle marque la fenêtre à redessiner quand
// l'image change.
func (a *app) stepGears(v *view, now time.Time) time.Time {
	if v.gears.IsZero() {
		return time.Time{}
	}
	el := now.Sub(v.gears)
	idx, ok := a.gearAnim().Frame(el)
	if !ok { // finie : les engrenages disparaissent
		v.gears, v.gearFrame = time.Time{}, nil
		a.dirty = true
		return time.Time{}
	}
	if f := a.gearAnim().Frames[idx]; f != v.gearFrame {
		v.gearFrame = f
		a.dirty = true
	}
	return v.gears.Add(gears.NextFrame(el))
}

// gearLayer : les engrenages du bonhomme i, centrés au-dessus de sa tête.
func (a *app) gearLayer(i int, v *view) []placed {
	if v.gearFrame == nil {
		return nil
	}
	s, u := v.gearFrame.Rect.Size(), a.ui
	center := a.slotsX0 + i*a.crowd.slot + spriteW/2 // centre horizontal du corps, en pixels d'art
	return []placed{{img: v.gearFrame, at: image.Pt((center-s.X/2)*u, a.ground-(gearBase+s.Y)*u), transient: true}}
}

// arrival donne la vue d'une session qui prend une place : un nouveau venu tombe d'un portail.
func (a *app) arrival(s *session.Session, now time.Time) *view {
	v := &view{sess: s}
	if a.appeared && a.portalFX != nil {
		v.born = now
	}
	return v
}

// resize adapte la fenêtre au nombre d'emplacements, autour du même axe vertical.
func (a *app) resize(n int) {
	if n == a.n {
		return
	}
	a.n = n
	if n == 0 {
		a.ov.Hide()
		a.shown = false
		return
	}
	if u := a.fitScale(n); u != a.ui {
		if opt.trace {
			fmt.Printf("échelle %d× (voulue %d×) pour %d emplacements\n", u, a.scale, n)
		}
		a.ui = u
	}
	u := a.ui
	f := a.frameFor(n)
	a.W, a.H, a.ground, a.below, a.slotsX0 = f.w, f.h, f.ground, f.below, f.g.slotsX0
	island := image.NewNRGBA(image.Rect(0, 0, a.W, a.H)) // île cachée : rien
	if f.g.sections > 0 {
		island = a.buildIsland(f.g.sections, f.g.islandX*u, f.ground-a.terr.Feet*u)
	}
	a.ov.Resize(a.W, a.H, island)
	// la fenêtre change de taille : elle ne doit pas déborder de l'écran ni passer sous
	// la barre des tâches (centerX et top gardent le choix de l'utilisateur)
	a.ov.SetPosition(a.fit(a.centerX-a.W/2, a.top))
	if !a.shown {
		a.ov.Show()
		a.shown = true
	}
	a.dirty = true
}

// startDust fige le bonhomme dans sa pose et prépare sa désagrégation.
func (a *app) startDust(v *view, now time.Time) {
	v.dying, v.dustAt = now, 0
	if a.tipView == v {
		a.hideTip()
	}
	img, at, ok := a.poseImage(v)
	if !ok { // jamais résolu, donc jamais dessiné : il part sans rien montrer
		v.dying = now.Add(-snap.Duration)
		return
	}
	v.dust = snap.New(img, at, a.rng)
}

// poseImage compose la pose actuelle du bonhomme (corps, yeux, effets) en une image, et
// donne où la poser : dans le repère de l'emplacement, x depuis le bord gauche du corps,
// y depuis la ligne des pieds. Faux s'il n'a jamais été résolu.
func (a *app) poseImage(v *view) (img *image.NRGBA, at image.Point, ok bool) {
	ls, _, err := a.dress(v) // l'équipement part en poussière avec lui
	if err != nil {
		return nil, image.Point{}, false
	}
	var r image.Rectangle
	for _, l := range ls {
		r = r.Union(l.Image.Bounds().Add(l.At))
	}
	img = image.NewNRGBA(r)
	for _, l := range ls {
		draw.Draw(img, l.Image.Bounds().Add(l.At), l.Image, image.Point{}, draw.Over)
	}
	return img, image.Pt(r.Min.X, r.Min.Y-ls[0].Image.Bounds().Dy()), true
}

// dustOrigin : où se trouve, dans la fenêtre (pixels d'art), le repère de la
// désagrégation du bonhomme i : le bord gauche de son corps, sur la ligne des pieds.
func (a *app) dustOrigin(i int) image.Point {
	return image.Pt(a.slotsX0+i*a.crowd.slot, a.ground/a.ui)
}

// dustLayer : la désagrégation du bonhomme i à l'instant du dernier update, dessinée
// dans une image de la taille de la fenêtre (pixels d'art), refaite à chaque image.
func (a *app) dustLayer(i int, v *view) []placed {
	w, h := a.W/a.ui, a.H/a.ui
	if v.dustBuf == nil || v.dustBuf.Rect.Dx() != w || v.dustBuf.Rect.Dy() != h {
		v.dustBuf = image.NewNRGBA(image.Rect(0, 0, w, h))
	}
	clear(v.dustBuf.Pix)
	if v.dust != nil {
		v.dust.Draw(v.dustBuf, a.dustOrigin(i), v.dustAt)
	}
	return []placed{{img: v.dustBuf, transient: true}}
}

// portalLayer : l'apparition du bonhomme i à l'instant du dernier update, dessinée
// dans une image de la taille de la fenêtre (pixels d'art), refaite à chaque image.
func (a *app) portalLayer(i int, v *view) []placed {
	w, h := a.W/a.ui, a.H/a.ui
	if v.dustBuf == nil || v.dustBuf.Rect.Dx() != w || v.dustBuf.Rect.Dy() != h {
		v.dustBuf = image.NewNRGBA(image.Rect(0, 0, w, h))
	}
	clear(v.dustBuf.Pix)
	a.drawPortal(v.dustBuf, i, v.bornAt)
	return []placed{{img: v.dustBuf, transient: true}}
}

// drawPortal dessine l'apparition du bonhomme i à l'instant t dans buf (pixels d'art,
// taille de la fenêtre) : un portail ovale qui s'ouvre depuis son centre au-dessus de
// l'emplacement, et le clawd neutre qui en tombe tout droit jusqu'au sol.
func (a *app) drawPortal(buf *image.NRGBA, i int, t time.Duration) {
	slotX := a.slotsX0 + i*a.crowd.slot
	centerX := slotX + spriteW/2
	ground := a.ground / a.ui
	ls, err := a.char.Layers("normal", a.char.At("normal", 0), "neutral") // corps neutre, statique
	if err != nil {
		return
	}
	landTop := ground - ls[0].Image.Bounds().Dy() // y du haut du corps une fois posé
	// le portail (derrière), juste au-dessus de la tête, ouvert/fermé depuis son centre
	ph, cy := 0, 0
	if a.portalFX != nil {
		ph = a.portalFX.Bounds().Dy()
		cy = landTop - 2 - ph/2
		if sc := portalScale(t); sc > 0 {
			pw := a.portalFX.Bounds().Dx()
			sw, sh := max(1, int(math.Round(float64(pw)*sc))), max(1, int(math.Round(float64(ph)*sc)))
			scaleBlit(buf, a.portalFX, centerX-sw/2, cy-sh/2, sw, sh)
		}
	}
	// le clawd neutre (devant) tombe du portail jusqu'au sol, tout droit
	if top, show := fallTop(t, cy-ph/2, landTop); show {
		for _, l := range ls {
			r := l.Image.Bounds().Add(image.Pt(slotX+l.At.X, top+l.At.Y))
			draw.Draw(buf, r, l.Image, l.Image.Bounds().Min, draw.Over)
		}
	}
}

// portalScale : l'échelle du portail à l'instant t — 0→1 à l'ouverture, 1 pendant la
// chute, puis 1→0 à la fermeture.
func portalScale(t time.Duration) float64 {
	switch {
	case t < portalOpen:
		x := float64(t) / float64(portalOpen)
		return 1 - (1-x)*(1-x) // ouverture qui ralentit
	case t < portalShut:
		return 1
	case t < portalDur:
		x := float64(t-portalShut) / float64(portalDur-portalShut)
		return 1 - x*x // fermeture qui accélère
	}
	return 0
}

// fallTop : le y (pixels d'art) du haut du corps du clawd qui tombe, en ligne droite
// de startTop à landTop ; show est faux tant qu'il n'a pas commencé à tomber.
func fallTop(t time.Duration, startTop, landTop int) (top int, show bool) {
	switch {
	case t < fallStart:
		return 0, false
	case t >= fallEnd:
		return landTop, true
	}
	x := float64(t-fallStart) / float64(fallEnd-fallStart)
	return startTop + int(math.Round(float64(landTop-startTop)*x)), true
}

// scaleBlit dessine src agrandi/réduit (au plus proche) dans dst, coin en (dx,dy),
// taille dw×dh, en composant par-dessus ce qui s'y trouve ; ce qui déborde est coupé.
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

// dismiss : clic du milieu, en démo. Le bonhomme visé s'en va (sa session se
// termine) : de quoi voir sa désagrégation.
func (a *app) dismiss(x, y float32) {
	if v, ok := a.viewAt(x, y); ok && opt.demo {
		a.post(session.Event{Session: v.sess.ID, Name: "SessionEnd"})
	}
}

// seedDemo remplit le Store de quatre sessions qui montrent chacune un aspect, et
// des sous-agents (demoAgents).
func (a *app) seedDemo(now time.Time) {
	if opt.pin != "" { // un seul bonhomme, dont l'aspect est imposé par update
		a.store.Apply(session.Event{Session: "pin", Name: "SessionStart", Cwd: opt.pin, Transcript: demoJournal(55, "Épinglé : "+opt.pin)}, now)
		if c, ok := team.ParseColor(opt.team); ok { // vérifier l'équipement : -team or [-chief]
			if opt.chief {
				a.teams.CreateWith("pin", "pin", c)
			} else { // un ouvrier : son chef est absent de l'île, l'équipe vit par lui
				a.teams.CreateWith("pin", "chef-absent", c)
				a.teams.Join("pin", "pin")
				a.teams.Leave("chef-absent")
			}
		}
		if opt.hat != "" { // vérifier un chapeau : -hat sombrero
			a.setHat("pin", opt.hat)
		}
		return
	}
	if opt.teams {
		a.seedTeamsDemo(now)
		return
	}
	if opt.hats {
		a.seedHatsDemo(now)
		return
	}
	if opt.resume || opt.clear { // un seul bonhomme, qui « reprend » (ou « efface ») une session toutes les quelques secondes
		a.store.Apply(session.Event{Session: "reprise-0", Name: "SessionStart", Cwd: "resume", Transcript: demoJournal(40, "Session reprise")}, now)
		a.demoRelay(0)
		return
	}
	a.store.Apply(session.Event{Session: "démarrage", Name: "SessionStart", Cwd: "démarrage", Transcript: demoJournal(35, "Refonte de la page d'accueil")}, now)
	a.store.Apply(session.Event{Session: "fini", Name: "Stop", Cwd: "réponse finie", Transcript: demoJournal(70, "Correction du bug de pagination dans la liste")}, now)
	a.store.Apply(session.Event{Session: "attend", Name: "PermissionRequest", Cwd: "attend", Tool: "Bash", Transcript: demoJournal(92, "Un titre de session volontairement très long pour montrer que le nom est coupé à cinquante caractères")}, now)
	a.store.Apply(session.Event{Session: "équipe", Name: "UserPromptSubmit", Cwd: "sous-agents", Transcript: demoJournal(50, "Une équipe de sous-agents")}, now)
	a.demoAgents(now)
}

// seedTeamsDemo (-teams) : deux équipes et un clawd hors équipe. Les sessions arrivent
// mêlées, l'île les regroupe : chaque chef suivi de ses ouvriers. Les couleurs suivent les
// vraies règles (tirées au hasard, la pioche par défaut en dernier). Le premier chef mine (casque de
// 3/4), le second compacte (casque posé au sol) ; un clic du milieu fait partir un membre.
// Pour voir le sommeil sans attendre : -happy 3s -neutral 3s -sad 3s.
func (a *app) seedTeamsDemo(now time.Time) {
	ev := func(id, name, tool string, pct int, title string) {
		a.store.Apply(session.Event{Session: id, Name: name, Cwd: "équipes", Tool: tool, Transcript: demoJournal(pct, title)}, now)
	}
	ev("solo", "Stop", "", 30, "Un clawd hors équipe")
	ev("chef-1", "UserPromptSubmit", "", 45, "Chef : refonte de l'API")
	ev("chef-2", "PreCompact", "", 88, "Chef : migration de la base")
	ev("ouvrier-1a", "Stop", "", 25, "Ouvrier : routes")
	ev("ouvrier-2a", "UserPromptSubmit", "", 60, "Ouvrier : scripts SQL")
	ev("ouvrier-1b", "PermissionRequest", "Bash", 70, "Ouvrier : tests")
	ev("ouvrier-2b", "Stop", "", 15, "Ouvrier : sauvegardes")
	a.teams.Create("demo-1", "chef-1")
	a.teams.Join("demo-1", "ouvrier-1a")
	a.teams.Join("demo-1", "ouvrier-1b")
	a.teams.Create("demo-2", "chef-2")
	a.teams.Join("demo-2", "ouvrier-2a")
	a.teams.Join("demo-2", "ouvrier-2b")
}

// seedHatsDemo (-hats) : un clawd par chapeau, les poses en alternance (repos, minage,
// attente, compactage) ; le clic droit change le chapeau de chacun.
func (a *app) seedHatsDemo(now time.Time) {
	if a.equip == nil {
		return
	}
	events := []string{"Stop", "UserPromptSubmit", "PermissionRequest", "PreCompact"}
	for i, h := range a.equip.Hats() {
		id := "chapeau-" + h.ID
		a.store.Apply(session.Event{Session: id, Name: events[i%len(events)], Cwd: "chapeaux", Tool: "Bash", Transcript: demoJournal(20+7*i, h.Name)}, now)
		a.hatOf()[id] = h.ID
	}
}

const (
	demoCrewMax  = 14                      // au plus fort, plus de sous-agents que de places : la flèche
	demoCrewStep = 900 * time.Millisecond  // d'un sous-agent qui arrive (ou qui part) au suivant
	demoCrewHold = 3000 * time.Millisecond // pause quand l'équipe est au complet
)

// demoAgents donne des sous-agents à la démo. « fini » en a trois qui l'attendent
// (throttle), « attend » quatre (son panneau passe devant) ; ils ne partent jamais et
// reçoivent un événement chaque minute pour ne pas être oubliés (AgentExpire).
// « équipe », au travail, voit les siens arriver et repartir en boucle (demoCrew).
func (a *app) demoAgents(now time.Time) {
	var keep []session.Event
	for _, s := range []struct {
		sess string
		n    int
	}{{"fini", 3}, {"attend", 4}} {
		for k := range s.n {
			ev := session.Event{Session: s.sess, Name: "PreToolUse", Tool: "Read", Agent: fmt.Sprintf("%s-%d", s.sess, k), AgentType: "general-purpose"}
			a.store.Apply(ev, now)
			keep = append(keep, ev)
		}
	}
	go func() {
		for range time.Tick(time.Minute) {
			for _, ev := range keep {
				a.post(ev)
			}
		}
	}()
	a.demoCrew(0)
}

// demoCrew : un cycle de l'équipe. Le parent se (re)met au travail, puis un sous-agent
// de plus toutes les demoCrewStep jusqu'à demoCrewMax ; une pause ; puis le plus ancien
// finit, un par un ; une pause, et ça recommence. Un sur quatre rend tout de suite son
// outil : muet, il devient une petite particule au bout d'AgentActive.
func (a *app) demoCrew(cycle int) {
	const parent = "équipe"
	a.post(session.Event{Session: parent, Name: "UserPromptSubmit"}) // un clic l'a peut-être arrêté
	id := func(k int) string { return fmt.Sprintf("%s-%d-%d", parent, cycle, k) }
	var grow, shrink func(k int)
	grow = func(k int) {
		if k == demoCrewMax {
			time.AfterFunc(demoCrewHold, func() { shrink(0) })
			return
		}
		a.post(session.Event{Session: parent, Name: "PreToolUse", Tool: "Read", Agent: id(k), AgentType: "general-purpose"})
		if k%4 == 3 {
			a.post(session.Event{Session: parent, Name: "PostToolUse", Tool: "Read", Agent: id(k)})
		}
		time.AfterFunc(demoCrewStep, func() { grow(k + 1) })
	}
	shrink = func(k int) {
		if k == demoCrewMax {
			time.AfterFunc(demoCrewHold/2, func() { a.demoCrew(cycle + 1) })
			return
		}
		a.post(session.Event{Session: parent, Name: "SubagentStop", Agent: id(k)})
		time.AfterFunc(demoCrewStep, func() { shrink(k + 1) })
	}
	grow(0)
}

// demoRelay rejoue en boucle ce que fait Claude Code à un /resume (ou un /clear avec
// -clear) : la session n se termine (SessionEnd), la suivante démarre (SessionStart).
// Une pause après la fin de l'animation laisse voir le clawd seul.
func (a *app) demoRelay(n int) {
	kind, wait := "resume", gears.Duration
	if opt.clear {
		kind, wait = "clear", burst.Duration
	}
	time.AfterFunc(wait+1500*time.Millisecond, func() {
		a.post(session.Event{Session: fmt.Sprintf("reprise-%d", n), Name: "SessionEnd", Reason: kind})
		time.AfterFunc(60*time.Millisecond, func() {
			a.post(session.Event{Session: fmt.Sprintf("reprise-%d", n+1), Name: "SessionStart", Cwd: kind, Source: kind, Transcript: demoJournal(40, "Session reprise")})
			a.demoRelay(n + 1)
		})
	})
}

// demoVisitor fait arriver un clawd par un portail (entrée « Faire venir un clawd » du
// menu de l'icône, en démo) ; un clic du milieu le renvoie en poussière, comme tout
// bonhomme de la démo. Chaque visiteur est une session à part : on peut en faire venir
// plusieurs.
func (a *app) demoVisitor() {
	demoVisitors++
	a.post(session.Event{Session: fmt.Sprintf("visiteur-%d", demoVisitors), Name: "SessionStart", Cwd: "portail", Transcript: demoJournal(20, "Débarqué d'un portail")})
}

var demoVisitors int // visiteurs venus depuis le lancement (fil de la boucle seulement)

// demoJournal écrit un journal factice dont le dernier message remplit percent % d'une
// fenêtre de 200 000 tokens, pour montrer la barre de contexte en démo. Le fichier est
// retiré à la sortie (voir removeDemoJournals).
func demoJournal(percent int, title string) string {
	if len(demoJournals) == 0 { // restes d'une démo tuée sans sortie propre
		stale, _ := filepath.Glob(filepath.Join(os.TempDir(), "peons-demo-*.jsonl"))
		for _, p := range stale {
			if st, err := os.Stat(p); err == nil && time.Since(st.ModTime()) > 10*time.Minute {
				os.Remove(p)
			}
		}
	}
	f, err := os.CreateTemp("", "peons-demo-*.jsonl")
	if err != nil {
		return ""
	}
	defer f.Close()
	fmt.Fprintf(f, `{"type":"ai-title","aiTitle":%q}`+"\n", title)
	fmt.Fprintf(f, `{"type":"assistant","message":{"model":"claude-opus-4-5","usage":{"input_tokens":%d,"output_tokens":0}}}`+"\n", 200_000*percent/100)
	demoJournals = append(demoJournals, f.Name())
	return f.Name()
}

var demoJournals []string

func removeDemoJournals() {
	for _, p := range demoJournals {
		os.Remove(p)
	}
}

// viewAt donne le bonhomme dont un pixel opaque est sous le point (x, y) de la
// fenêtre ; l'herbe ne compte pas (elle sert à glisser la fenêtre). Ce que dessine
// un bonhomme déborde de son écart (sa bulle passe au-dessus du suivant) : tous
// sont essayés, le dernier dessiné d'abord.
func (a *app) viewAt(x, y float32) (*view, bool) {
	for i := len(a.views) - 1; i >= 0; i-- {
		v := a.views[i]
		if !v.dying.IsZero() || !v.born.IsZero() || v.burst != nil { // il s'en va, il arrive ou il éclate : on ne le pointe pas
			continue
		}
		for _, p := range a.layout(i, v) {
			dx, dy := int(x)-p.at.X, int(y)-p.at.Y
			if dx < 0 || dy < 0 { // la division tronque vers zéro : à gauche ou au-dessus, ce n'est pas le pixel 0
				continue
			}
			px, py := dx/a.ui, dy/a.ui
			if image.Pt(px, py).In(p.img.Bounds()) && p.img.NRGBAAt(px, py).A != 0 {
				return v, true
			}
		}
	}
	return nil, false
}

func (a *app) selectAt(x, y float32) {
	if v, ok := a.viewAt(x, y); ok {
		a.selected = v.sess.ID
	}
}

// click : clic gauche simple sur la fenêtre. Il choisit le bonhomme (les réglages
// montrent son détail) et met le terminal de sa session au premier plan. En démo, il le
// fait travailler puis terminer. (Le clic droit ouvre son menu : menu.go.)
func (a *app) click(x, y float32) {
	v, ok := a.viewAt(x, y)
	if !ok {
		return
	}
	id := v.sess.ID
	a.selected = id
	if pid := v.sess.PID; pid != 0 { // met son terminal au premier plan, pour la retrouver
		go proc.Focus(pid, v.sess.Title())
	}
	if !opt.demo {
		return
	}
	a.post(session.Event{Session: id, Name: "UserPromptSubmit"})
	time.AfterFunc(opt.work, func() { a.post(session.Event{Session: id, Name: "Stop"}) })
}

// layout renvoie les calques affichés maintenant pour la vue, placés à l'écran
// (pixels) ; pour un bonhomme qui s'en va, sa désagrégation.
func (a *app) layout(i int, v *view) []placed {
	out, _ := a.layoutParts(i, v)
	return out
}

// layoutParts : layout, et l'indice du premier calque « de devant » (particules des
// sous-agents, effets du corps, engrenages). L'overlay dessine en deux passes (Draw) :
// d'abord corps, yeux et équipement de tous les bonhommes, puis ce qui est devant pour
// tous. Ainsi la bulle de sommeil, le panneau, la roche ou le piston d'un bonhomme passent
// devant le chapeau de son voisin quand ils se croisent, plutôt que d'écarter tout le
// monde (accepté par l'utilisateur le 15/12/2026). Désagrégation, portail et explosion
// sont tout entiers devant : leurs pixels volent au-dessus des voisins.
func (a *app) layoutParts(i int, v *view) (out []placed, front int) {
	if !v.dying.IsZero() {
		return a.dustLayer(i, v), 0
	}
	if !v.born.IsZero() {
		return a.portalLayer(i, v), 0
	}
	if v.burst != nil {
		return a.burstLayer(i, v), 0
	}
	ls, k, err := a.dress(v)
	if err != nil {
		panic(err)
	}
	// le corps et ses yeux (et l'équipement, chapeau compris), les particules des
	// sous-agents au-dessus de la tête, puis les effets du corps : ce qui monte jusqu'aux
	// particules (panneau d'attente, bulle, piston, roche qui retombe) passe devant elles.
	// Le corps reste le premier calque (l'étiquette s'y ancre), les engrenages du /resume
	// le dernier.
	ps := a.place(i, ls)
	out = make([]placed, 0, len(ps)+len(v.particles)+1)
	out = append(append(append(out, ps[:k]...), v.particles...), ps[k:]...)
	return append(out, a.gearLayer(i, v)...), k
}

// place positionne des calques dans l'emplacement i : l'image du corps (premier
// calque) pose ses pieds sur la ligne du sol.
func (a *app) place(i int, ls []avatar.Sprite) []placed {
	u := a.ui
	x0 := (a.slotsX0 + i*a.crowd.slot) * u
	y0 := a.ground - ls[0].Image.Bounds().Dy()*u
	out := make([]placed, len(ls))
	for k, l := range ls {
		out[k] = placed{img: l.Image, at: image.Pt(x0+l.At.X*u, y0+l.At.Y*u)}
	}
	return out
}

type placed struct {
	img       *image.NRGBA
	at        image.Point
	transient bool // redessinée à chaque image (désagrégation) : pas de cache de texture
}

const (
	// agentBase : bas d'une particule, en pixels d'art au-dessus du sol — juste
	// au-dessus de la tête. Hauteur fixe (les particules ne sautent pas quand le corps
	// respire ou change de taille) ; chaque agent y ajoute son propre décalage.
	agentBase = 29
	// agentStaggerMax : décalage de hauteur maximal d'une particule (tiré de son id),
	// pour qu'elles ne flottent pas toutes au même niveau.
	agentStaggerMax = 3
	// gearBase : bas des engrenages du /resume, en pixels d'art au-dessus du sol (un peu
	// au-dessus de la tête) ; la fenêtre leur garde la place (voir frameFor).
	gearBase = 24

	agentStep = 10 // écart horizontal voulu d'une particule à la suivante (≥ 2 px entre sprites)
	agentCell = 7  // largeur et hauteur de la plus grande particule ; les plus petites y sont centrées
)

// agentRows : les rangées de particules au-dessus de la tête, de bas en haut : combien
// chacune en porte et sa hauteur au-dessus de la première, en pixels d'art. À plusieurs
// rangées, elles sont en quinconce : une rangée sur deux est décalée d'un demi-pas et
// en porte une de moins, si bien que le tas n'est jamais plus large qu'une rangée
// pleine, qui tient au-dessus de son propre clawd sans passer au-dessus des voisins.
// Hauteurs : deux rangées voisines s'emboîtent sans se toucher à 4 px d'écart ; la
// troisième, à l'aplomb de la première, en demande 9 pour que leurs pointes ne se
// touchent pas quand l'une flotte et pas l'autre (la flèche agent_overflow, plus large
// en bas, flotte au rythme de sa voisine : voir layoutAgents). Le tout tient dans les 44 px que la
// fenêtre réserve au-dessus du sol (TestAgentStackFitsAboveTheHead).
var agentRows = [...]struct{ cap, at int }{{4, 0}, {3, 4}, {4, 9}}

// agentSpot : une place pour une particule : sa rangée (agentRows) et le décalage
// horizontal de son centre par rapport au centre du corps, en pixels d'art.
type agentSpot struct{ row, x int }

// agentSpots : les places de n particules (arrangeAgents). Au-delà de ce que portent
// les agentRows, n'en rend que ce nombre : layoutAgents met alors la flèche
// agent_overflow à la dernière place. Le résultat est partagé : ne pas le modifier.
func agentSpots(n int) []agentSpot { return agentLayouts[min(n, len(agentLayouts)-1)] }

// agentLayouts[n] : les places de n particules, calculées une fois pour toutes.
var agentLayouts = func() [][]agentSpot {
	capacity := 0
	for _, r := range agentRows {
		capacity += r.cap
	}
	out := make([][]agentSpot, capacity+1)
	for n := range out {
		out[n] = arrangeAgents(n)
	}
	return out
}()

// arrangeAgents range n particules (au plus ce que portent les agentRows) sur le moins
// de rangées possible, à parts égales : une rangée n'en porte jamais plus d'une de plus
// qu'une autre. Chaque rangée est centrée, mais deux rangées voisines doivent rester en
// quinconce : celle qui tomberait à l'aplomb de la rangée du dessous se décale d'un
// demi-pas vers la gauche (layoutAgents recentre le tas). Entre les répartitions
// égales, celle qui demande le moins de décalages (8 : 3 + 2 + 3 plutôt que 3 + 3 + 2),
// puis la plus lourde en bas (5 : 3 + 2 plutôt que 2 + 3) ; jamais plus large qu'une
// rangée pleine.
func arrangeAgents(n int) []agentSpot {
	if n <= 0 {
		return nil
	}
	rows, room, widest := 0, 0, 0
	for _, r := range agentRows {
		widest = max(widest, r.cap)
	}
	for room < n && rows < len(agentRows) {
		room += agentRows[rows].cap
		rows++
	}
	var best []agentSpot
	fewest := 0
	// extra : les rangées qui en portent une de plus, un bit par rangée ; dans l'ordre
	// croissant, les rangées du bas passent d'abord (à égalité, la première est gardée)
	for extra := 0; extra < 1<<rows; extra++ {
		if bits.OnesCount(uint(extra)) != n%rows {
			continue
		}
		var spots []agentSpot
		shifts, lo, hi, prev := 0, 0, 0, 0 // prev : la première place de la rangée du dessous
		fits := true
		for r := range rows {
			m := n/rows + (extra>>r)&1
			if m > agentRows[r].cap {
				fits = false
				break
			}
			first := -(m - 1) // en demi-pas : les m places centrées sont -(m-1), -(m-3)… m-1
			if r > 0 && (first-prev)%2 == 0 {
				first--
				shifts++
			}
			lo, hi = min(lo, first), max(hi, first+2*(m-1))
			for j := range m {
				spots = append(spots, agentSpot{row: r, x: (first + 2*j) * agentStep / 2})
			}
			prev = first
		}
		if fits && hi-lo <= 2*(widest-1) && (best == nil || shifts < fewest) {
			best, fewest = spots, shifts
		}
	}
	return best
}

// loadAgentFX charge les trois sprites des particules de sous-agents (idle, working,
// throttle) et la flèche qui signale ceux qui n'ont plus de place (overflow).
func loadAgentFX() (map[session.AgentKind]*image.NRGBA, *image.NRGBA, error) {
	files := map[session.AgentKind]string{
		session.AgentIdle:     avatar.FXDir + "/agent_idle.png",
		session.AgentWorking:  avatar.FXDir + "/agent_working.png",
		session.AgentThrottle: avatar.FXDir + "/agent_throttle.png",
	}
	out := make(map[session.AgentKind]*image.NRGBA, len(files))
	for kind, name := range files {
		img, err := avatar.LoadImage(assets.FS, name)
		if err != nil {
			return nil, nil, err
		}
		out[kind] = img
	}
	more, err := avatar.LoadImage(assets.FS, avatar.FXDir+"/agent_overflow.png")
	if err != nil {
		return nil, nil, err
	}
	return out, more, nil
}

// layoutAgents place les particules des sous-agents du bonhomme i au-dessus de sa
// tête : une par agent vivant, du plus ancien au plus récent, de gauche à droite et
// de bas en haut (agentSpots), chacune flottant de ±1 px à son propre rythme (tiré de
// son id, désynchronisé des autres et du corps). Une seule rangée garde son aspect :
// chaque particule à sa propre hauteur (agentHover). À plusieurs, elles se calent sur
// leur rangée et le tas descend s'il le faut pour tenir dans la fenêtre. Trop d'agents :
// la dernière place montre la flèche agent_overflow, qui flotte comme les autres.
// Renvoie le prochain instant où une particule change de hauteur (pour reprogrammer
// un rendu), ou zéro s'il n'y en a pas.
func (a *app) layoutAgents(i int, v *view, states []session.AgentState, now time.Time) (nextFlip time.Time) {
	v.particles = v.particles[:0]
	spots := agentSpots(len(states))
	if len(spots) == 0 {
		return time.Time{}
	}
	u := a.ui
	wArt := a.W / u
	center := a.slotsX0 + i*a.crowd.slot + spriteW/2 // centre horizontal du corps, en pixels d'art
	lo, hi := spots[0].x, spots[0].x
	for _, s := range spots {
		lo, hi = min(lo, s.x), max(hi, s.x)
	}
	w := hi - lo + agentCell
	left := max(1, min(center-w/2, wArt-1-w)) // le tas centré sur le corps, sans déborder de la fenêtre
	rows := spots[len(spots)-1].row + 1
	base := agentBase
	if rows > 1 { // le haut de la dernière rangée, flottement compris, reste dans la fenêtre
		base = min(agentBase, a.ground/u-agentRows[rows-1].at-agentCell-1)
	}
	more := len(states) > len(spots)
	// la flèche (dernière place, en haut à droite) flotte au rythme de l'étoile sur
	// laquelle elle s'appuie, en bas à gauche : plus large en bas que les étoiles, elle
	// la toucherait quand l'une monte et pas l'autre
	arrow := ""
	if more {
		last := spots[len(spots)-1]
		arrow = "overflow:" + v.sess.ID
		for j, s := range spots {
			if s.row == last.row-1 && s.x == last.x-agentStep/2 {
				arrow = states[j].ID
			}
		}
	}
	for k, s := range spots {
		img, id := a.agentMore, arrow
		if !more || k < len(spots)-1 {
			img, id = a.agentFX[states[k].Kind], states[k].ID
		}
		if img == nil {
			continue
		}
		period, phase, stagger := agentHover(id)
		if f := nextHoverFlip(now, period, phase); nextFlip.IsZero() || f.Before(nextFlip) {
			nextFlip = f
		}
		bottom := base + agentRows[s.row].at // bas de sa cellule
		if rows == 1 {
			bottom += stagger
		}
		pw, ph := img.Bounds().Dx(), img.Bounds().Dy()
		x := left + s.x - lo + (agentCell-pw)/2          // sprite centré dans sa cellule
		top := bottom + hoverUp(now, period, phase) + ph // haut, en px d'art au-dessus du sol
		if rows > 1 {
			top += (agentCell - ph) / 2 // et à mi-hauteur : une petite n'approche pas plus ses voisines qu'une grande
		}
		v.particles = append(v.particles, placed{img: img, at: image.Pt(x*u, a.ground-top*u), transient: true})
	}
	return nextFlip
}

// agentHover donne le flottement d'une particule, tiré de son agent_id : période et
// phase (stables, différentes d'un agent à l'autre, aucune synchro) et un décalage de
// hauteur fixe pour qu'elles ne soient pas toutes au même niveau.
func agentHover(id string) (period time.Duration, phase float64, stagger int) {
	h := fnv.New32a()
	h.Write([]byte(id))
	v := h.Sum32()
	period = time.Duration(700+v%800) * time.Millisecond // cycle complet 0,7–1,5 s
	phase = float64((v>>9)%1000) / 1000
	stagger = int((v >> 20) % (agentStaggerMax + 1))
	return period, phase, stagger
}

// blinkSeed : le rythme de clignement propre à un bonhomme, tiré de l'identifiant
// de sa session (stable, différent d'un bonhomme à l'autre).
func blinkSeed(id string) uint64 {
	h := fnv.New64a()
	h.Write([]byte(id))
	return h.Sum64()
}

// hoverUp vaut 1 pendant la moitié haute du cycle, 0 pendant l'autre : la particule
// monte d'un pixel puis redescend.
func hoverUp(now time.Time, period time.Duration, phase float64) int {
	if hoverFrac(now, period, phase) < 0.5 {
		return 1
	}
	return 0
}

// nextHoverFlip : l'instant du prochain changement de hauteur de la particule.
func nextHoverFlip(now time.Time, period time.Duration, phase float64) time.Time {
	f := hoverFrac(now, period, phase)
	boundary := 0.5
	if f >= 0.5 {
		boundary = 1
	}
	return now.Add(time.Duration((boundary - f) * float64(period)))
}

func hoverFrac(now time.Time, period time.Duration, phase float64) float64 {
	return math.Mod(float64(now.UnixNano())/float64(period)+phase, 1)
}

// particlesSig résume l'aspect courant des particules (sprite et position), pour
// savoir s'il faut redessiner.
func particlesSig(ps []placed) string {
	if len(ps) == 0 {
		return ""
	}
	var b strings.Builder
	for _, p := range ps {
		fmt.Fprintf(&b, "%p@%d,%d;", p.img, p.at.X, p.at.Y)
	}
	return b.String()
}

// manualSections : le nombre de sections centrales choisi par l'utilisateur, ou 0
// quand la taille de l'île est automatique.
func (a *app) manualSections() int {
	if a.prefs.IslandManual {
		return max(1, min(maxSections, a.prefs.IslandSections))
	}
	return 0
}

// islandSections : nombre de sections centrales de l'île pour n bonhommes. En
// automatique, juste assez pour les porter avec la zone de garde de chaque côté ;
// sinon le choix de l'utilisateur.
func (a *app) islandSections(n int) int {
	return islandGeometry(a.terr, a.crowd, n, a.manualSections(), 0).sections
}

// buildIsland assemble l'île de k sections centrales, agrandie à l'échelle de la
// fenêtre, en (x, y) d'une image de la taille de la fenêtre.
func (a *app) buildIsland(k, x, y int) *image.NRGBA {
	for len(a.picks) < k { // les sections déjà tirées gardent leur variante
		a.picks = append(a.picks, a.rng.Intn(len(a.terr.Centers)))
	}
	src := a.terr.Build(a.picks[:k])
	u := a.ui
	out := image.NewNRGBA(image.Rect(0, 0, a.W, a.H))
	b := src.Bounds()
	for sy := 0; sy < b.Dy(); sy++ {
		for sx := 0; sx < b.Dx(); sx++ {
			i := sy*src.Stride + 4*sx
			if src.Pix[i+3] == 0 {
				continue
			}
			for yy := 0; yy < u; yy++ {
				dy := y + sy*u + yy
				if dy < 0 || dy >= a.H {
					continue
				}
				for xx := 0; xx < u; xx++ {
					if dx := x + sx*u + xx; dx >= 0 && dx < a.W {
						copy(out.Pix[dy*out.Stride+4*dx:dy*out.Stride+4*dx+4], src.Pix[i:i+4])
					}
				}
			}
		}
	}
	return out
}

// setIslandAuto règle la taille automatique de l'île.
func (a *app) setIslandAuto(auto bool) {
	if auto != a.prefs.IslandManual {
		return
	}
	if !auto && a.prefs.IslandSections == 0 {
		a.prefs.IslandSections = a.islandSections(max(1, len(a.views))) // part de la taille actuelle
	}
	a.prefs.IslandManual = !auto
	a.savePrefs()
	a.n = -1 // reconstruit la fenêtre et l'île
	a.resize(a.slots())
}

// setIslandHidden cache ou remontre l'île. Les bonhommes ne bougent pas à l'écran :
// la fenêtre se refait autour d'eux, puis se recale dans l'écran s'il le faut.
func (a *app) setIslandHidden(hide bool) {
	if hide == a.prefs.HideIsland {
		return
	}
	n := max(1, a.slots())
	before := a.frameFor(n)
	a.prefs.HideIsland = hide
	after := a.frameFor(n)
	a.centerX, a.top = keepBodies(a.centerX, a.top, before, after, a.ui)
	if a.prefs.Placed {
		a.prefs.CenterX, a.prefs.Top = a.centerX, a.top
	}
	a.savePrefs()
	a.n = -1
	a.resize(a.slots())
}

// setIslandSections règle le nombre de sections centrales (taille manuelle).
func (a *app) setIslandSections(k int) {
	k = max(1, min(maxSections, k))
	if k == a.prefs.IslandSections {
		return
	}
	a.prefs.IslandSections = k
	a.savePrefs()
	a.n = -1
	a.resize(a.slots())
}
