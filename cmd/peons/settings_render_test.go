package main

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/image/font"
	"peons/internal/mood"
	"peons/internal/prefs"
	"peons/internal/session"
	"peons/internal/transcript"
)

// La fenêtre de réglages se compose hors écran (sans fenêtre Windows) à 1× et 2× :
// rien ne déborde de la largeur, les glissières sont là et leur poignée est le clawd.
// Avec PEONS_SETTINGS_PNG=<dossier>, l'image est enregistrée pour la regarder.
func TestSettingsRender(t *testing.T) {
	a := testApp(t, prefs.Prefs{AlwaysShow: true, IslandManual: true, IslandSections: 4})
	a.ov, a.cfg, a.tipSize = &fakeOverlay{}, mood.DefaultConfig, 1.75
	t0 := time.Now().Add(-3 * time.Minute)
	for _, id := range []string{"peons", "un-projet-au-nom-vraiment-tres-long-pour-voir-la-coupe", "glyph-portal"} {
		a.store.Apply(session.Event{Session: id, Name: "SessionStart", Cwd: `E:\Dev\` + id}, t0)
		a.store.Apply(session.Event{Session: id, Name: "UserPromptSubmit", Cwd: `E:\Dev\` + id}, t0.Add(time.Second))
	}
	a.store.Apply(session.Event{Session: "peons", Name: "PreToolUse", Tool: "Bash", Cwd: `E:\Dev\peons`}, t0.Add(2*time.Second))
	// un sous-agent de la session détaillée, actif à l'instant (au-delà de 2 min sans
	// événement, il serait oublié)
	a.store.Apply(session.Event{Session: "peons", Name: "PreToolUse", Agent: "a1", AgentType: "Explore", Tool: "Read", Cwd: `E:\Dev\peons`}, time.Now())
	clawd, err := a.char.Compose("normal", 0, "neutral")
	if err != nil {
		t.Fatal(err)
	}
	for k := 1; k <= 3; k++ {
		a.prefs.IslandManual = k != 3 // à 3× : l'île automatique, la glissière des sections grisée
		s := &settings{a: a, k: k}
		if err := s.loadFaces(); err != nil {
			t.Fatal(err)
		}
		s.pics[picClawd], s.pics[picClawdOff] = handlePics(clawd, k)
		s.backdrop = lawnBackdrop(a.terr, k)
		s.W = s.p(setW)
		s.H = s.build(time.Now())
		s.canvas = image.NewRGBA(image.Rect(0, 0, s.W, s.H))
		s.paint(0)

		for _, o := range s.ops {
			if o.fixed && (o.r.Dx() >= s.W-2*s.k || o.r.In(s.closeRect())) { // le fond de l'en-tête, le cadre, la croix dans le coin : contre le bord, exprès
				continue
			}
			right := o.r.Max.X
			if o.kind == opText {
				right = o.r.Min.X + s.measure(o.text, o.style)
			}
			if right > s.W-s.p(setPanel) || o.r.Min.X < s.p(setPanel) {
				t.Errorf("k=%d : %v déborde (%d…%d, fenêtre %d) : %q", k, o.kind, o.r.Min.X, right, s.W, o.text)
			}
		}
		keys := map[string]bool{}
		for _, sl := range s.sliders {
			keys[sl.key] = true
			if sl.key == "island" && (sl.set == nil) != !a.prefs.IslandManual {
				t.Errorf("k=%d : sections de l'île %v, réglage manuel %v", k, sl.set != nil, a.prefs.IslandManual)
			}
			if sl.r.Dy() != s.pics[picClawd].Rect.Dy() {
				t.Errorf("k=%d : glissière %s haute de %d, la poignée de %d", k, sl.key, sl.r.Dy(), s.pics[picClawd].Rect.Dy())
			}
		}
		for _, key := range []string{"scale", "tip", "island", "happy", "neutral", "sad", "expire"} {
			if !keys[key] {
				t.Errorf("k=%d : pas de glissière %q", k, key)
			}
		}
		texts := map[string]bool{}
		for _, o := range s.ops {
			if o.kind == opText {
				texts[o.text] = true
			}
		}
		if !texts["Sous-agents"] || !texts["1 (au travail)"] {
			t.Errorf("k=%d : le détail ne montre pas le sous-agent au travail", k)
		}
		s.closeFaces()

		savePreview(t, s, "settings-"+string(rune('0'+k))+"x.png")
	}
}

// Le bouton en haut à droite du panneau « Détail » le replie (−) à son titre, puis
// le déplie (+) ; l'état est retenu dans les préférences.
func TestDetailPanelFolds(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir()) // toggleDetail enregistre prefs.json
	a := testApp(t, prefs.Prefs{})
	a.ov, a.cfg, a.tipSize = &fakeOverlay{}, mood.DefaultConfig, 1
	a.store.Apply(session.Event{Session: "s", Name: "SessionStart", Cwd: `E:\Dev\peons`}, time.Now())
	s := &settings{a: a, k: 1}
	if err := s.loadFaces(); err != nil {
		t.Fatal(err)
	}
	defer s.closeFaces()
	s.W = s.p(setW)
	if clawd, err := a.char.Compose("normal", 0, "neutral"); err == nil {
		s.pics[picClawd], s.pics[picClawdOff] = handlePics(clawd, 1)
	}
	s.backdrop = lawnBackdrop(a.terr, 1)

	// fold : le texte du premier bouton ("−" ou "+"), celui du détail (les paramètres
	// avancés, repliables aussi, viennent après), et s'il y a la ligne « État »
	fold := func() (label string, at image.Point, rows bool) {
		for _, o := range s.ops {
			if o.kind == opText && (o.text == "−" || o.text == "+") && label == "" {
				label, at = o.text, o.r.Min
			}
			rows = rows || o.kind == opText && o.text == "État"
		}
		return label, at, rows
	}
	open := s.build(time.Now())
	label, at, rows := fold()
	if label != "−" || !rows {
		t.Fatalf("déplié : bouton %q, lignes du détail %v ; attendu « − » et les lignes", label, rows)
	}
	if at.X < s.p(setW-setM-foldBox) {
		t.Errorf("bouton en x=%d : attendu en haut à droite (≥ %d)", at.X, s.p(setW-setM-foldBox))
	}
	// box : le rectangle du bouton (sa zone cliquable) et celui de son panneau
	box := func(at image.Point) (btn, panel image.Rectangle) {
		for _, h := range s.hits {
			if at.In(h.r) && h.r.Dx() == s.p(foldBox) {
				btn = h.r
			}
		}
		for _, o := range s.ops {
			if o.kind == opPanel && btn.In(o.r) {
				panel = o.r
			}
		}
		return btn, panel
	}
	openBtn, openPanel := box(at)
	if openBtn.Dy() != s.p(foldBox) || openPanel.Empty() {
		t.Fatalf("bouton %v dans le panneau %v", openBtn, openPanel)
	}
	s.release(at.X+s.p(2), at.Y+s.p(4))
	if !a.prefs.DetailFolded {
		t.Fatal("le − n'a pas replié le détail")
	}
	shut := s.build(time.Now())
	if label, at, rows = fold(); label != "+" || rows {
		t.Fatalf("replié : bouton %q, lignes du détail %v ; attendu « + » et aucune ligne", label, rows)
	}
	if shut >= open {
		t.Errorf("replié, la fenêtre ne raccourcit pas : %d contre %d", shut, open)
	}
	// replié, le panneau n'est plus que la zone du titre : le bouton y est centré
	// verticalement (autant de marge au-dessus qu'en dessous, bords exclus), et il n'a
	// pas bougé, donc déplié il est centré entre le bord haut et le filet
	btn, panel := box(at)
	if btn != openBtn {
		t.Errorf("le bouton bouge quand on replie : %v puis %v", openBtn, btn)
	}
	above, below := btn.Min.Y-(panel.Min.Y+s.k), (panel.Max.Y-s.k)-btn.Max.Y
	if above != below || above < 0 {
		t.Errorf("bouton pas centré dans la zone du titre : %d px au-dessus, %d en dessous", above, below)
	}
	if panel.Min.Y != openPanel.Min.Y {
		t.Errorf("le panneau bouge quand on replie : y=%d puis %d", openPanel.Min.Y, panel.Min.Y)
	}
	if saved, ok := prefs.Load(); !ok || !saved.DetailFolded {
		t.Error("l'état replié n'est pas retenu dans prefs.json")
	}
	s.canvas = image.NewRGBA(image.Rect(0, 0, s.W, shut))
	s.H = shut
	s.paint(0)
	savePreview(t, s, "settings-folded.png")

	s.release(at.X+s.p(2), at.Y+s.p(4))
	if a.prefs.DetailFolded {
		t.Fatal("le + n'a pas déplié le détail")
	}
	if s.build(time.Now()) != open {
		t.Error("déplié de nouveau, la fenêtre n'a pas retrouvé sa hauteur")
	}
}

// Les options expliquées (« Toujours afficher », « Chapeau automatique ») : une pastille
// « i » juste après le libellé ; survoler le libellé ou la pastille montre la bulle,
// survoler la case, non. Île cachée : « Taille de l'île automatique », « Sections » et
// « Toujours afficher » sont grisées et ne répondent plus, leur bulle reste lisible.
func TestOptionInfo(t *testing.T) {
	old := hatsEnabled
	t.Cleanup(func() { hatsEnabled = old })
	hatsEnabled = false
	{ // chapeaux désactivés (hatsEnabled) : pas de case « Chapeau automatique »
		a := testApp(t, prefs.Prefs{})
		a.ov, a.cfg, a.tipSize = &fakeOverlay{}, mood.DefaultConfig, 1
		s := &settings{a: a, k: 1}
		if err := s.loadFaces(); err != nil {
			t.Fatal(err)
		}
		s.W = s.p(setW)
		s.build(time.Now())
		for _, o := range s.ops {
			if o.kind == opText && o.text == "Chapeau automatique" {
				t.Error("chapeaux désactivés : la case « Chapeau automatique » ne doit pas paraître")
			}
		}
		s.closeFaces()
	}
	hatsEnabled = true
	for _, c := range []struct{ label, info string }{
		{"Toujours afficher", "Affiche l'île, vide, même sans session."},
		{"Chapeau automatique", "À son apparition, un clawd a un chapeau aléatoire."},
	} {
		a := testApp(t, prefs.Prefs{})
		a.ov, a.cfg, a.tipSize = &fakeOverlay{}, mood.DefaultConfig, 1
		s := &settings{a: a, k: 1}
		if err := s.loadFaces(); err != nil {
			t.Fatal(err)
		}
		s.W = s.p(setW)
		find := func(text string) (image.Point, bool) {
			for _, o := range s.ops {
				if o.kind == opText && o.text == text {
					return o.r.Min, true
				}
			}
			return image.Point{}, false
		}
		bubble := func() bool {
			_, ok := find(c.info)
			return ok
		}
		s.build(time.Now())
		label, ok := find(c.label)
		if !ok {
			t.Fatalf("%q introuvable", c.label)
		}
		lw := s.measure(c.label, styleBody)
		// la pastille : des pixels pleins juste après le libellé, sur sa ligne
		mark := image.Pt(label.X+lw+s.p(6)+s.p(4), label.Y+s.p(4))
		if bubble() {
			t.Fatalf("%s : pas de bulle sans survol", c.label)
		}
		for name, at := range map[string]image.Point{"libellé": label.Add(image.Pt(4, 4)), "pastille": mark} {
			s.mouse, s.hasMouse = at, true
			s.build(time.Now())
			if !bubble() {
				t.Errorf("%s : survol du %s, la bulle doit paraître", c.label, name)
			}
		}
		// pas de trou entre le libellé et la pastille
		s.mouse = image.Pt(label.X+lw+s.p(3), label.Y+s.p(4))
		s.build(time.Now())
		if !bubble() {
			t.Errorf("%s : entre le libellé et la pastille, la bulle doit rester", c.label)
		}
		// la pastille, centrée sur les capitales du libellé (à un pixel d'art près)
		var gy0, gy1 int = -1, -1
		for _, o := range s.ops {
			if o.kind == opFill && o.r.Min.X >= label.X+lw && o.r.Min.X < label.X+lw+s.p(20) && o.r.Min.Y >= label.Y-s.p(4) && o.r.Max.Y <= label.Y+s.p(20) {
				if gy0 < 0 || o.r.Min.Y < gy0 {
					gy0 = o.r.Min.Y
				}
				gy1 = max(gy1, o.r.Max.Y)
			}
		}
		caps, _ := font.BoundString(s.faces[styleBody], "H")
		base := label.Y + s.faces[styleBody].Metrics().Ascent.Ceil()
		if d := (gy0 + gy1) - (2*base + caps.Min.Y.Round() + caps.Max.Y.Round()); d < -2*s.k || d > 2*s.k {
			t.Errorf("%s : pastille en %d..%d, les capitales en %d..%d", c.label, gy0, gy1, base+caps.Min.Y.Round(), base+caps.Max.Y.Round())
		}
		// la bulle colle à la ligne, reste ouverte à son survol, et avale le clic
		box := s.info.box
		if box.Empty() || box.Min.Y != s.info.zone.Max.Y {
			t.Fatalf("%s : bulle %v, ligne %v : elle doit coller dessous", c.label, box, s.info.zone)
		}
		s.mouse = image.Pt(box.Max.X-s.p(2), box.Max.Y-s.p(2))
		s.build(time.Now())
		if !bubble() {
			t.Errorf("%s : survolée, la bulle reste ouverte", c.label)
		}
		if s.press(s.mouse.X, s.mouse.Y) {
			t.Errorf("%s : un appui sur la bulle ne prend pas la glissière dessous", c.label)
		}
		s.mouse = image.Pt(s.p(setM)+2, label.Y+4) // la case elle-même
		s.build(time.Now())
		s.build(time.Now())
		if bubble() {
			t.Errorf("%s : survol de la case, pas de bulle", c.label)
		}
		if c.label == "Chapeau automatique" {
			s.mouse = mark
			h := s.build(time.Now())
			s.canvas = image.NewRGBA(image.Rect(0, 0, s.W, h))
			s.H = h
			s.paint(0)
			savePreview(t, s, "settings-info.png")
		}
		s.closeFaces()
	}

	// île cachée : grisées et muettes
	a := testApp(t, prefs.Prefs{HideIsland: true})
	a.ov, a.cfg, a.tipSize = &fakeOverlay{}, mood.DefaultConfig, 1
	s := &settings{a: a, k: 1}
	if err := s.loadFaces(); err != nil {
		t.Fatal(err)
	}
	defer s.closeFaces()
	s.W = s.p(setW)
	s.build(time.Now())
	for _, o := range s.ops {
		if o.kind != opText {
			continue
		}
		switch o.text {
		case "Taille de l'île automatique", "Toujours afficher", "Sections de l'île":
			if o.col != colFaint && o.col != colMuted {
				t.Errorf("île cachée : %q doit être grisé", o.text)
			}
			for _, h := range s.hits {
				if o.r.Min.Add(image.Pt(2, 2)).In(h.r) {
					t.Errorf("île cachée : %q ne doit plus répondre", o.text)
				}
			}
		case "Chapeau automatique":
			if o.col != colText {
				t.Error("île cachée : « Chapeau automatique » reste actif")
			}
		}
	}
	h := s.build(time.Now())
	s.canvas = image.NewRGBA(image.Rect(0, 0, s.W, h))
	s.H = h
	s.paint(0)
	savePreview(t, s, "settings-no-island.png")
}

// L'en-tête est fixe : défilé, le titre et la croix ne bougent pas et cachent ce qui passe
// dessous ; un clic dans l'en-tête ne va qu'à la croix, qui ferme. Aucun pixel n'a un alpha
// nul (la fenêtre est superposée : il laisserait passer le clic à travers elle).
func TestSettingsHeader(t *testing.T) {
	a := testApp(t, prefs.Prefs{})
	a.ov, a.cfg, a.tipSize = &fakeOverlay{}, mood.DefaultConfig, 1
	s := &settings{a: a, k: 1}
	if err := s.loadFaces(); err != nil {
		t.Fatal(err)
	}
	defer s.closeFaces()
	s.W = s.p(setW)
	s.backdrop = lawnBackdrop(a.terr, 1)
	full := s.build(time.Now())
	s.H = full / 2 // la moitié : il faut défiler
	s.scroll = s.p(100)
	s.build(time.Now())
	s.canvas = image.NewRGBA(image.Rect(0, 0, s.W, s.H))
	s.contentH = full // comme draw : la barre de défilement en dépend
	s.paint(full - s.H)
	var title image.Point
	for _, o := range s.ops {
		if o.kind == opText && o.text == "Peons" && o.col == colText {
			if !o.fixed {
				t.Fatal("le titre doit être fixe")
			}
			title = o.r.Min
		}
	}
	if title.Y != s.p(14) {
		t.Errorf("titre en %v, attendu en haut de la fenêtre malgré le défilement", title)
	}
	for i := 3; i < len(s.canvas.Pix); i += 4 {
		if s.canvas.Pix[i] == 0 {
			t.Fatal("un pixel transparent laisserait passer le clic")
		}
	}
	savePreview(t, s, "settings-header.png")
	pendingActions.Store(0)
	hits := 0
	for i := range s.hits { // un clic dans l'en-tête ne va pas au contenu caché dessous
		act := s.hits[i].act
		s.hits[i].act = func() { hits++; act() }
	}
	for y := 0; y < s.headerH(); y += s.k * 3 {
		for x := 0; x < s.W; x += s.k * 7 {
			if !image.Pt(x, y).In(s.closeRect()) {
				s.release(x, y)
			}
		}
	}
	if hits != 0 || pendingActions.Load() != 0 {
		t.Fatalf("clic dans l'en-tête : %d action(s) du contenu, fermeture %v", hits, pendingActions.Load() != 0)
	}
	c := s.closeRect()
	s.release(c.Min.X+c.Dx()/2, c.Min.Y+c.Dy()/2)
	if pendingActions.Swap(0)&actCloseSettings == 0 {
		t.Fatal("la croix ferme la fenêtre")
	}
}

// « Thème de cette fenêtre » : une liste déroulante, l'herbe par défaut. Un clic la
// déroule, un clic sur « Terre » la choisit : couleurs et fond changent aussitôt, le
// choix est retenu. Un clic ailleurs referme la liste sans rien changer, et la liste
// ouverte couvre ce qui est dessous.
func TestThemeSelect(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Cleanup(func() { useTheme(themes[0]) })
	a := testApp(t, prefs.Prefs{})
	a.ov, a.cfg, a.tipSize = &fakeOverlay{}, mood.DefaultConfig, 1
	s := &settings{a: a, k: 1}
	if err := s.loadFaces(); err != nil {
		t.Fatal(err)
	}
	defer s.closeFaces()
	a.set = s
	s.W = s.p(setW)
	s.applyTheme()
	if colPanel != themeGrass.panel || s.backdrop == nil {
		t.Fatalf("par défaut : panneaux %v, fond %v ; attendu l'herbe", colPanel, s.backdrop != nil)
	}
	find := func(text string) (image.Point, bool) {
		for _, o := range s.ops {
			if o.kind == opText && o.text == text {
				return o.r.Min, true
			}
		}
		return image.Point{}, false
	}
	click := func(p image.Point) {
		s.press(p.X, p.Y)
		s.release(p.X, p.Y)
		s.build(time.Now())
	}
	render := func(name string) {
		s.H = s.build(time.Now())
		s.build(time.Now())
		s.canvas = image.NewRGBA(image.Rect(0, 0, s.W, s.H))
		s.paint(0)
		savePreview(t, s, name)
	}
	s.build(time.Now())
	cur, ok := find("Herbe")
	if !ok {
		t.Fatal("la case du thème ne montre pas « Herbe »")
	}
	if _, ok := find("Terre"); ok {
		t.Fatal("liste fermée : « Terre » ne doit pas paraître")
	}
	click(cur.Add(image.Pt(2, 2)))
	terre, ok := find("Terre")
	if s.dropKey != "theme" || !ok {
		t.Fatalf("après un clic : liste %q, « Terre » visible %v", s.dropKey, ok)
	}
	if !terre.In(s.drop.list) || terre.Y <= cur.Y {
		t.Errorf("« Terre » en %v : attendu dans la liste %v, sous la case", terre, s.drop.list)
	}
	render("settings-theme-open.png")

	// un clic ailleurs : la liste se referme, rien d'autre ne bouge
	before := a.prefs
	click(image.Pt(s.p(setM)+2, s.H-s.p(40)))
	if s.dropKey != "" || a.prefs.Theme != before.Theme || a.prefs.AdvancedOpen != before.AdvancedOpen {
		t.Fatalf("clic ailleurs : liste %q, thème %q", s.dropKey, a.prefs.Theme)
	}

	click(cur.Add(image.Pt(2, 2)))
	terre, _ = find("Terre")
	click(terre.Add(image.Pt(2, 2)))
	if a.prefs.Theme != "terre" || s.dropKey != "" {
		t.Fatalf("après « Terre » : thème %q, liste %q", a.prefs.Theme, s.dropKey)
	}
	if colPanel != themeDirt.panel || colAccent != themeDirt.accent || colDim.A == 0 {
		t.Error("la terre n'a pas pris ses couleurs")
	}
	if s.backdrop == nil || s.backdrop.Rect.Dx() != 128*dirtScale {
		t.Errorf("fond de terre : %v", s.backdrop)
	}
	if _, ok := find("Terre"); !ok {
		t.Error("la case doit montrer « Terre »")
	}
	if saved, ok := prefs.Load(); !ok || saved.Theme != "terre" {
		t.Error("le thème n'est pas retenu dans prefs.json")
	}
	render("settings-terre.png")
}

// Sous l'en-tête, le contenu défilé ne s'arrête pas net : il se fond dans l'herbe, en
// ease-out (il réapparaît plus vite qu'en ligne droite), jusqu'à disparaître contre
// l'en-tête. Tout en haut, rien n'est coupé : pas de fondu ; il monte avec le défilement.
func TestHeaderFade(t *testing.T) {
	for k := 1; k <= 2; k++ {
		s := &settings{k: k}
		for i := range fadeH {
			if a := s.fadeAlpha(i, 0); a != 0 {
				t.Fatalf("k=%d : sans défilement, rangée %d voilée à %d", k, i, a)
			}
		}
		full := s.p(fadeH)
		prev := 0x100
		for i := range fadeH {
			a := int(s.fadeAlpha(i, full))
			if a >= prev {
				t.Fatalf("k=%d : rangée %d voilée à %d, pas moins que la précédente (%d)", k, i, a, prev)
			}
			prev = a
			// ease-out : le contenu (1 − voile) est au-dessus de la droite qui va de 0 à 1
			if line := 1 - (float64(i)+0.5)/fadeH; float64(a)/0xff > line+0.01 {
				t.Errorf("k=%d : rangée %d voilée à %d, plus que linéaire (%.0f)", k, i, a, line*0xff)
			}
		}
		if s.fadeAlpha(0, full) < 0xf0 || s.fadeAlpha(fadeH-1, full) > 0x04 {
			t.Errorf("k=%d : fondu de %d à %d, attendu presque plein contre l'en-tête, presque nul en bas", k, s.fadeAlpha(0, full), s.fadeAlpha(fadeH-1, full))
		}
		if half, whole := s.fadeAlpha(0, full/2), s.fadeAlpha(0, full); half >= whole || half == 0 {
			t.Errorf("k=%d : à mi-défilement, %d contre %d : le fondu doit monter avec le défilement", k, half, whole)
		}
	}
}

// « Paramètres avancés » : replié par défaut ; déplié, le tableau des fenêtres de
// contexte montre les modèles connus et ceux des sessions. Un clic sur une ligne passe
// à la valeur suivante, retenue dans prefs.json et appliquée aussitôt ; revenir à la
// valeur d'origine efface le réglage.
func TestAdvancedContextWindows(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Cleanup(func() { transcript.SetOverrides(nil); transcript.SetHidden(nil) })
	a := testApp(t, prefs.Prefs{})
	a.ov, a.cfg, a.tipSize = &fakeOverlay{}, mood.DefaultConfig, 1
	s := &settings{a: a, k: 1}
	if err := s.loadFaces(); err != nil {
		t.Fatal(err)
	}
	defer s.closeFaces()
	s.W = s.p(setW)
	find := func(text string) (image.Point, bool) {
		for _, o := range s.ops {
			if o.kind == opText && o.text == text {
				return o.r.Min, true
			}
		}
		return image.Point{}, false
	}
	s.build(time.Now())
	if _, ok := find("claude-opus-5-5"); ok {
		t.Fatal("replié par défaut : pas de tableau")
	}
	title, ok := find("PARAMÈTRES AVANCÉS")
	if !ok {
		t.Fatal("pas de panneau « Paramètres avancés »")
	}
	// le bouton + sur la ligne du titre
	for _, h := range s.hits {
		if h.r.Dx() == s.p(foldBox) && h.r.Min.Y <= title.Y+s.p(8) && h.r.Max.Y >= title.Y {
			h.act()
		}
	}
	if !a.prefs.AdvancedOpen {
		t.Fatal("le + n'a pas déplié les paramètres avancés")
	}
	render := func(name string) {
		s.H = s.build(time.Now()) // tout visible : pas de défilement
		s.build(time.Now())       // le cadre de la fenêtre, à cette hauteur
		s.canvas = image.NewRGBA(image.Rect(0, 0, s.W, s.H))
		s.paint(0)
		savePreview(t, s, name)
	}
	render("settings-advanced.png")
	row, ok := find("opus-5-5")
	if !ok {
		t.Fatal("opus-5-5 absent du tableau")
	}
	if _, ok := find("opus-4"); ok {
		t.Error("un modèle retiré n'est pas proposé")
	}
	if w := transcript.WindowFor("claude-opus-5-5", 1000); w != transcript.LargeWindow {
		t.Fatalf("Opus 5.5 : %d, attendu un million par défaut", w)
	}
	typed := func(text string) {
		for _, c := range text {
			s.typeChar(c)
		}
		s.typeChar('\r')
		s.build(time.Now())
	}

	// un clic sur la ligne ouvre la saisie, valeur sélectionnée : la frappe la remplace
	s.release(row.X+s.p(4), row.Y+s.p(4))
	if s.edit.key != editWindowOf+"claude-opus-5-5" || s.edit.text != "1000000" || !s.edit.fresh {
		t.Fatalf("saisie %+v, attendu celle d'opus-5-5, « 1000000 » sélectionné", s.edit)
	}
	render("settings-advanced-select.png")
	for _, c := range "k3x5 0,5.0-0" { // seuls les chiffres entrent ; une lettre ne vide pas la sélection
		s.typeChar(c)
		if c == 'k' && (s.edit.text != "1000000" || !s.edit.fresh) {
			t.Fatalf("une lettre a touché la saisie : %+v", s.edit)
		}
	}
	if s.edit.text != "350500" {
		t.Fatalf("saisie %q, attendu 350500", s.edit.text)
	}
	render("settings-advanced-edit.png")
	var drawn []string
	for _, o := range s.ops {
		if o.kind == opText && o.r.Min.In(s.edit.box) { // o.r est vide : In le dirait dans tout rectangle
			drawn = append(drawn, o.text)
		}
	}
	if len(drawn) != 2 || drawn[0] != "350" || drawn[1] != "500" {
		t.Errorf("champ : %q, attendu les groupes « 350 » « 500 »", drawn)
	}
	s.typeChar('\r')
	if s.edit.key != "" {
		t.Fatalf("Entrée : saisie toujours ouverte %+v", s.edit)
	}
	if w := transcript.WindowFor("claude-opus-5-5", 1000); w != 350_500 {
		t.Errorf("après saisie : %d, attendu 350500", w)
	}
	if saved, ok := prefs.Load(); !ok || saved.ContextWindows["claude-opus-5-5"] != 350_500 {
		t.Errorf("réglage non retenu dans prefs.json : %+v", saved.ContextWindows)
	}
	s.build(time.Now())
	if p, _ := find("opus-5-5"); p != row {
		t.Errorf("la ligne a bougé : %v puis %v", row, p)
	}
	for _, o := range s.ops {
		if o.kind == opText && o.text == "opus-5-5" && o.col != colAccent {
			t.Error("réglé à la main : le modèle doit passer en orange")
		}
	}

	// une saisie refusée reste ouverte, signalée ; Échap (cancelEdit) l'abandonne
	if p, _ := find("350K"); p.Y != row.Y {
		t.Error("350 500 s'affiche « 350K »")
	}
	s.release(row.X+s.p(4), row.Y+s.p(4))
	typed("5")
	if !s.edit.bad || transcript.WindowFor("claude-opus-5-5", 1000) != 350_500 {
		t.Errorf("« 5 » : saisie %+v, fenêtre %d", s.edit, transcript.WindowFor("claude-opus-5-5", 1000))
	}
	s.cancelEdit()

	// ajouter un modèle : son nom, puis sa fenêtre
	add, ok := find("+ Ajouter un modèle")
	if !ok {
		t.Fatal("pas de case « + Ajouter un modèle »")
	}
	s.release(add.X+s.p(2), add.Y+s.p(2))
	if s.edit.key != editAddModel || s.edit.text != "claude-" {
		t.Fatalf("ajout : saisie %+v", s.edit)
	}
	typed("test-9[1m]")
	if s.edit.key != editWindowOf+"claude-test-9" {
		t.Fatalf("après le nom : saisie %+v, attendu la fenêtre de claude-test-9", s.edit)
	}
	typed("1250000")
	if w := transcript.WindowFor("claude-test-9", 0); w != 1_250_000 {
		t.Errorf("modèle ajouté : %d, attendu 1250000", w)
	}
	if _, ok := find("1M25"); !ok {
		t.Error("1 250 000 s'affiche « 1M25 »")
	}
	if _, ok := find("test-9"); !ok {
		t.Error("le modèle ajouté n'est pas dans le tableau")
	}
	render("settings-advanced-added.png")

	// × : chaque ligne a le sien ; il retire le modèle, réglé ou non, connu ou ajouté
	for _, m := range []string{"opus-5-5", "test-9", "haiku-4-5"} {
		p, ok := find(m)
		if !ok {
			t.Fatalf("%s absent avant le ×", m)
		}
		removed := false
		for _, o := range s.ops {
			if o.kind == opText && o.text == "×" && o.r.Min.Y == p.Y && o.r.Min.X > p.X && o.r.Min.X-p.X < s.p(210) {
				s.release(o.r.Min.X+s.p(1), o.r.Min.Y+s.p(2))
				removed = true
				break
			}
		}
		s.build(time.Now())
		if _, ok := find(m); !removed || ok {
			t.Errorf("× : %s doit quitter la liste", m)
		}
	}
	if a.prefs.ContextWindows != nil {
		t.Errorf("après les ×, réglages %v, attendu aucun", a.prefs.ContextWindows)
	}
	if !slices.Equal(a.prefs.HiddenModels, []string{"claude-opus-5-5", "claude-test-9", "claude-haiku-4-5"}) {
		t.Errorf("modèles retirés %v", a.prefs.HiddenModels)
	}
	if w := transcript.WindowFor("claude-opus-5-5", 1000); w != transcript.DefaultWindow {
		t.Errorf("opus-5-5 retiré : %d, attendu la fenêtre d'un modèle inconnu", w)
	}
	render("settings-advanced-removed.png")

	// le rajouter le remet, à sa valeur du tableau
	add, _ = find("+ Ajouter un modèle")
	s.release(add.X+s.p(2), add.Y+s.p(2))
	typed("opus-5-5")
	s.cancelEdit() // la saisie de sa fenêtre, ouverte d'elle-même
	s.build(time.Now())
	if _, ok := find("opus-5-5"); !ok || transcript.WindowFor("claude-opus-5-5", 1000) != transcript.LargeWindow {
		t.Errorf("opus-5-5 rajouté : listé %v, fenêtre %d", ok, transcript.WindowFor("claude-opus-5-5", 1000))
	}
	if slices.Contains(a.prefs.HiddenModels, "claude-opus-5-5") {
		t.Error("rajouté, opus-5-5 ne doit plus être retiré")
	}
}

// La pastille « i » du tableau porte son explication : plus de texte d'aide dans le panneau.
func TestAdvancedInfo(t *testing.T) {
	a := testApp(t, prefs.Prefs{AdvancedOpen: true})
	a.ov, a.cfg, a.tipSize = &fakeOverlay{}, mood.DefaultConfig, 1
	s := &settings{a: a, k: 1}
	if err := s.loadFaces(); err != nil {
		t.Fatal(err)
	}
	defer s.closeFaces()
	s.W = s.p(setW)
	s.build(time.Now())
	var label image.Point
	for _, o := range s.ops {
		if o.kind == opText && o.text == "Fenêtre de contexte par modèle" {
			label = o.r.Min
		}
		if o.kind == opText && strings.Contains(o.text, "journal") {
			t.Errorf("l'explication est dans le panneau : %q", o.text)
		}
	}
	s.mouse, s.hasMouse = label.Add(image.Pt(4, 4)), true
	s.build(time.Now())
	if s.info.text != ctxWindowInfo {
		t.Fatalf("survol du libellé : bulle %q", s.info.text)
	}
	h := s.build(time.Now())
	s.canvas = image.NewRGBA(image.Rect(0, 0, s.W, h))
	s.H = h
	s.build(time.Now())
	s.paint(0)
	savePreview(t, s, "settings-advanced-info.png")
}

func TestParseWindow(t *testing.T) {
	for in, want := range map[string]int{"400000": 400_000, "1000000": 1_000_000, "010000": 10_000, "100000000": 100_000_000} {
		if got, ok := parseWindow(in); !ok || got != want {
			t.Errorf("parseWindow(%q) = %d, %v ; attendu %d", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "350k", "1.5M", "400 000", "-10000", "+10000", "9999", "100000001"} {
		if got, ok := parseWindow(in); ok {
			t.Errorf("parseWindow(%q) = %d accepté, attendu refusé", in, got)
		}
	}
	for in, want := range map[int]string{
		245_000: "245K", 999_999: "999K", 350_500: "350K", 1_000_000: "1M", 1_000_999: "1M",
		1_200_000: "1M2", 1_250_000: "1M25", 1_005_000: "1M005", 12_340_000: "12M34",
	} {
		if got := fmtWindow(in); got != want {
			t.Errorf("fmtWindow(%d) = %q, attendu %q", in, got, want)
		}
	}
	for in, want := range map[string][]string{"": nil, "5": {"5"}, "123456": {"123", "456"}, "1000000": {"1", "000", "000"}, "12345": {"12", "345"}} {
		if got := digitGroups(in); !slices.Equal(got, want) {
			t.Errorf("digitGroups(%q) = %q, attendu %q", in, got, want)
		}
	}
	for in, ok := range map[string]bool{"claude-x-1": true, "Claude-Opus-9[1m]": true, "claude-": false, "claude": false, "a b": false, "-x": false} {
		if _, got := parseModel(in); got != ok {
			t.Errorf("parseModel(%q) : %v, attendu %v", in, got, ok)
		}
	}
}

// savePreview enregistre le canevas en PNG si PEONS_SETTINGS_PNG donne un dossier.
func savePreview(t *testing.T, s *settings, name string) {
	dir := os.Getenv("PEONS_SETTINGS_PNG")
	if dir == "" {
		return
	}
	out := image.NewRGBA(s.canvas.Rect) // le canevas a rouge et bleu échangés
	for i := 0; i < len(out.Pix); i += 4 {
		p := s.canvas.Pix[i:]
		out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = p[2], p[1], p[0], 0xff
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, out); err != nil {
		t.Fatal(err)
	}
}
