package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"peons/internal/avatar"
	"peons/internal/equip"
	"peons/internal/mood"
	"peons/internal/session"
	"peons/internal/team"
)

// fakeTip : une étiquette qui retient ce qu'on lui montre.
type fakeTip struct {
	shown bool
	hides int // combien de fois elle a été cachée
}

func (f *fakeTip) Show(tipInfo) { f.shown = true }
func (f *fakeTip) Hide()        { f.shown, f.hides = false, f.hides+1 }
func (f *fakeTip) Destroy()     {}

// fakeMenu : une fenêtre de menu de taille fixe, des lignes de 10 px, posée où place le dit.
type fakeMenu struct {
	shown bool
	panel menuPanel
}

func (f *fakeMenu) Show(p menuPanel, place func(image.Point, []image.Rectangle) image.Point) (image.Rectangle, []image.Rectangle) {
	f.shown, f.panel = true, p
	var rows []image.Rectangle
	for i := range p.items {
		rows = append(rows, image.Rect(0, 2+10*i, 100, 12+10*i))
	}
	size := image.Pt(100, 4+10*len(p.items))
	at := place(size, rows)
	return image.Rectangle{Min: at, Max: at.Add(size)}, rows
}
func (f *fakeMenu) Hide()    { f.shown = false }
func (f *fakeMenu) Destroy() {}

// hatApp : teamApp, avec une étiquette et des fenêtres de menu factices, et deux clawd.
// withHats active les chapeaux (hatsEnabled) le temps du test, quel que soit le réglage livré.
func withHats(t *testing.T) {
	old := hatsEnabled
	hatsEnabled = true
	t.Cleanup(func() { hatsEnabled = old })
}

func hatApp(t *testing.T) (*app, *fakeTip, [2]*fakeMenu, time.Time) {
	t.Helper()
	withHats(t)
	a := teamApp(t)
	tip, menus := &fakeTip{}, [2]*fakeMenu{{}, {}}
	a.tip, a.menuWin = tip, [2]menuWindow{menus[0], menus[1]}
	a.hatsFile = filepath.Join(t.TempDir(), "hats.json")
	t0 := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	for _, id := range []string{"a", "b"} {
		a.store.Apply(session.Event{Session: id, Name: "Stop", Cwd: id}, t0)
	}
	a.update(t0)
	return a, tip, menus, t0
}

// bodyPoint : un pixel opaque du corps du bonhomme i, dans la fenêtre.
func bodyPoint(a *app, i int) (float32, float32) {
	body := a.layout(i, a.views[i])[0]
	b := body.img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if body.img.NRGBAAt(x, y).A != 0 {
				return float32(body.at.X + (x-b.Min.X)*a.ui + a.ui/2), float32(body.at.Y + (y-b.Min.Y)*a.ui + a.ui/2)
			}
		}
	}
	panic("corps vide")
}

// Un chapeau se voit, écarte les clawd juste ce qu'il faut, se garde d'un lancement à
// l'autre, passe à la suite de la session (/resume, /clear) et part avec elle.
func TestHatLifecycle(t *testing.T) {
	a, _, _, t0 := hatApp(t)
	a.setHat("a", "sombrero")
	if a.crowd != a.crowds[crowdKey(false, true)] {
		t.Errorf("avec un chapeau : écart %d, attendu %d", a.crowd.slot, a.crowds[2].slot)
	}
	ls, _, _ := a.dress(a.views[0])
	if !slices.ContainsFunc(ls, func(l avatar.Sprite) bool { return l.Image == a.equip.Hat("sombrero").Head.Image }) {
		t.Fatal("le chapeau doit être dessiné")
	}
	a.setHat("a", equip.HelmetID) // le casque ne se met pas à la main
	if a.hats["a"] != "sombrero" {
		t.Fatal("le casque ne se choisit pas")
	}

	// sauvé, relu par un autre lancement
	b, _, _, _ := hatApp(t)
	b.hatsFile = a.hatsFile
	b.loadHats()
	if b.hats["a"] != "sombrero" {
		t.Fatalf("relu : %v", b.hats)
	}

	// la suite de la session le reprend
	a.relayHat("a", "a2")
	if a.hats["a2"] != "sombrero" || a.hats["a"] != "" {
		t.Fatalf("relais : %v", a.hats)
	}
	a.relayHat("a2", "a")

	// la session part : une fois désagrégée, son chapeau est oublié, et l'écart revient
	a.store.Apply(session.Event{Session: "a", Name: "SessionEnd"}, t0.Add(time.Second))
	a.update(t0.Add(time.Second))
	if a.hats["a"] == "" {
		t.Fatal("le chapeau part en poussière avec lui, pas avant")
	}
	a.update(t0.Add(6 * time.Second))
	if a.hats["a"] != "" || a.crowd != a.crowds[0] {
		t.Fatalf("après son départ : %v, écart %d", a.hats, a.crowd.slot)
	}
}

// Un chef porte le casque ; son chapeau revient quand l'équipe n'est plus. Son menu grise
// « Chapeau ».
func TestHatUnderTheHelmet(t *testing.T) {
	a, _, _, t0 := hatApp(t)
	a.setHat("a", "fedora")
	a.teams.Create("t", "a")
	a.update(t0.Add(time.Second))
	if a.equip.Worn(a.outfit("a")) == a.equip.Hat("fedora") {
		t.Fatal("le chef montre son casque, pas son chapeau")
	}
	x, y := bodyPoint(a, slices.IndexFunc(a.views, func(v *view) bool { return v.sess.ID == "a" }))
	a.openMenu(x, y, 500, 500, t0)
	if items := a.mainItems(); !items[itemIndex(items, itemHat)].disabled {
		t.Error("« Chapeau » est grisé pour un chef")
	}
	a.closeMenu()
	a.teams.Leave("a")
	a.update(t0.Add(2 * time.Second))
	if a.equip.Worn(a.outfit("a")) != a.equip.Hat("fedora") {
		t.Fatal("l'équipe finie, le chapeau revient")
	}
}

// Le menu : l'étiquette reste ouverte avec lui ; « Chapeau » ouvre le sous-menu, un
// chapeau choisi est coché et grisé sans que le menu se ferme ; « Terminer » demande
// confirmation, annulée quand la souris s'en va ; le menu se ferme quand la souris a
// quitté le menu et le clawd depuis menuGrace.
func TestContextMenu(t *testing.T) {
	a, tip, menus, t0 := hatApp(t)
	cur := image.Pt(500, 500)
	orig := cursorPos
	cursorPos = func() image.Point { return cur }
	t.Cleanup(func() { cursorPos = orig })
	opt.demo = true // « Terminer » s'active sans processus connu
	t.Cleanup(func() { opt.demo = false })

	x, y := bodyPoint(a, 1)
	a.openMenu(x, y, 500, 500, t0)
	if a.menu == nil || a.menu.view != a.views[1] || !tip.shown || a.tipView != a.views[1] || !menus[0].shown {
		t.Fatal("le clic droit ouvre le menu du clawd, avec son étiquette")
	}
	a.hover(0, 0) // la souris passe ailleurs sur l'île : l'étiquette ne bouge pas
	a.pointer(pointer{kind: pointerLeave})
	if !tip.shown || a.tipView != a.views[1] {
		t.Fatal("l'étiquette reste ouverte tant que le menu l'est")
	}
	items := menus[0].panel.items
	iEnd, iHat, iSet := itemIndex(items, itemEnd), itemIndex(items, itemHat), itemIndex(items, itemSettings)
	if len(items) != 3 || iEnd != 0 || iHat != 1 || iSet != 2 || items[iSet].label != "Options" || items[iSet].disabled {
		t.Fatalf("menu : %+v", items)
	}
	main := a.menu.wins[menuMain]
	row := func(win, i int) image.Point { return a.menu.rows[win][i].Min.Add(image.Pt(1, 1)) }

	// « Chapeau » : le sous-menu, à droite, sa première ligne en face
	cur = main.Min.Add(row(menuMain, iHat))
	a.menuPointer(menuInput{win: menuMain, pt: row(menuMain, iHat)}, t0)
	sub := a.menu.wins[menuSub]
	if !a.menu.subOpen || !menus[1].shown || sub.Min.X != main.Max.X || sub.Min.Y+a.menu.rows[menuSub][0].Min.Y != main.Min.Y+a.menu.rows[menuMain][iHat].Min.Y {
		t.Fatalf("sous-menu : ouvert %v, en %v (menu en %v)", a.menu.subOpen, sub, main)
	}
	if it := menus[1].panel.items[0]; it.label != "Aucun" || !it.checked || !it.disabled {
		t.Fatalf("sans chapeau, « Aucun » est coché et grisé : %+v", it)
	}
	// choisir le troisième chapeau : il est coché, grisé, le menu reste ouvert
	cur = sub.Min.Add(row(menuSub, 3))
	a.menuPointer(menuInput{win: menuSub, pt: row(menuSub, 3), click: true}, t0)
	want := a.equip.Hats()[2]
	if a.hats[a.views[1].sess.ID] != want.ID || a.menu == nil || !menus[1].shown {
		t.Fatalf("choix : %v, menu ouvert %v", a.hats, a.menu != nil)
	}
	if it := menus[1].panel.items[3]; !it.checked || !it.disabled || it.label != want.Name || menus[1].panel.items[0].checked {
		t.Fatalf("le chapeau porté est coché et grisé : %+v", it)
	}

	// « Terminer » : la confirmation, perdue en quittant la ligne
	cur = main.Min.Add(row(menuMain, iEnd))
	a.menuPointer(menuInput{win: menuMain, pt: row(menuMain, iEnd), click: true}, t0)
	if !a.menu.confirm || a.menu.subOpen || menus[0].panel.items[iEnd].label != "Confirmer ?" {
		t.Fatalf("premier clic sur « Terminer » : confirmation %v, sous-menu %v", a.menu.confirm, a.menu.subOpen)
	}
	cur = image.Pt(main.Min.X-200, main.Min.Y-200) // hors de tout
	a.tickMenu(t0)
	if a.menu.confirm {
		t.Fatal("la souris partie, la confirmation est annulée")
	}
	a.tickMenu(t0.Add(menuGrace / 2))
	if a.menu == nil {
		t.Fatal("trop tôt pour fermer")
	}
	cur = a.viewBounds(1, a.views[1]).Min.Add(image.Pt(1, 1)) // revenue sur le clawd : on repart de zéro
	a.tickMenu(t0.Add(menuGrace))
	cur = image.Pt(main.Min.X-200, main.Min.Y-200)
	a.tickMenu(t0.Add(menuGrace + time.Millisecond))
	if a.menu == nil {
		t.Fatal("le retour sur le clawd a remis le délai à zéro")
	}
	a.tickMenu(t0.Add(2*menuGrace + 2*time.Millisecond))
	if a.menu != nil || menus[0].shown || menus[1].shown || tip.shown {
		t.Fatal("la souris partie depuis menuGrace : menu et étiquette fermés")
	}

	// un clic sur l'île ferme le menu (celui du milieu : le gauche mettrait un terminal au premier plan)
	a.openMenu(x, y, 500, 500, t0)
	a.pointer(pointer{kind: pointerDown, middle: true, x: x, y: y})
	if a.menu != nil {
		t.Fatal("un clic sur l'île ferme le menu")
	}
}

// Chapeau automatique : les clawd déjà là restent nus ; chaque nouveau reçoit un chapeau
// que personne ne porte, tant qu'il en reste ; ensuite le cycle reprend dans l'ordre
// d'attribution. « Aucun » choisi à la main tient, et le désactiver laisse les chapeaux.
func TestAutoHat(t *testing.T) {
	a, _, _, t0 := hatApp(t) // a et b déjà là
	a.prefs.AutoHat = false
	a.setAutoHat(true)
	n := len(a.equip.Hats())
	arrive := func(id string, at time.Time) {
		a.store.Apply(session.Event{Session: id, Name: "Stop", Cwd: id}, at)
		a.update(at)
	}
	var order []string
	for i := range n {
		id := fmt.Sprintf("n%d", i)
		arrive(id, t0.Add(time.Duration(i+1)*time.Second))
		order = append(order, a.hats[id])
	}
	if a.hats["a"] != "" || a.hats["b"] != "" {
		t.Fatalf("les clawd déjà là restent nus : %q %q", a.hats["a"], a.hats["b"])
	}
	seen := map[string]bool{}
	for _, h := range order {
		if h == "" || seen[h] {
			t.Fatalf("doublon ou manque tant qu'il reste des chapeaux libres : %v", order)
		}
		seen[h] = true
	}
	// tous pris : le cycle reprend dans l'ordre d'attribution
	for i := range 3 {
		id := fmt.Sprintf("m%d", i)
		arrive(id, t0.Add(time.Duration(n+i+1)*time.Second))
		if a.hats[id] != order[i] {
			t.Fatalf("%s : %q, attendu %q (le %de attribué)", id, a.hats[id], order[i], i+1)
		}
	}
	// un chapeau libéré passe avant le cycle
	a.setHat("n5", "")
	arrive("x", t0.Add(time.Minute))
	if a.hats["x"] != order[5] {
		t.Fatalf("x : %q, attendu le chapeau libéré %q", a.hats["x"], order[5])
	}
	// « Aucun » tient : même session reprise par un nouveau tour, pas de chapeau
	a.update(t0.Add(2 * time.Minute))
	if a.hats["n5"] != "" {
		t.Fatalf("« Aucun » choisi à la main doit tenir : %q", a.hats["n5"])
	}
	// désactivé : les chapeaux restent, les nouveaux arrivent nus
	a.setAutoHat(false)
	arrive("y", t0.Add(3*time.Minute))
	if a.hats["y"] != "" || a.hats["n0"] != order[0] {
		t.Fatalf("désactivé : y %q, n0 %q", a.hats["y"], a.hats["n0"])
	}
}

// Chapeau automatique et équipes : un ouvrier recruté arrive nu (noté « Aucun », il le
// reste hors équipe) ; on peut toujours lui en mettre un à la main. Une session ordinaire
// arrivée en même temps en reçoit un.
func TestAutoHatSkipsWorkers(t *testing.T) {
	a, _, _, t0 := hatApp(t)
	a.prefs.AutoHat = false
	a.setAutoHat(true)
	a.teams.Create("t", "a")
	at := t0.Add(time.Second)
	for _, ev := range []session.Event{
		{Session: "w", Name: "Stop", Cwd: "w", Team: teamValue("t", "bois-1")},
		{Session: "solo", Name: "Stop", Cwd: "solo"},
	} {
		a.store.Apply(ev, at)
		a.joinFromEvent(ev)
	}
	a.update(at)
	if _, role, ok := a.teams.Of("w"); !ok || role != team.Ouvrier {
		t.Fatal("w doit avoir rejoint l'équipe")
	}
	if h, ok := a.hats["w"]; !ok || h != "" {
		t.Fatalf("l'ouvrier arrive nu, noté « Aucun » : %q (noté %v)", h, ok)
	}
	if a.hats["solo"] == "" {
		t.Fatal("une session hors équipe reçoit toujours son chapeau")
	}
	a.teams.Leave("w")
	a.update(t0.Add(2 * time.Second))
	if a.hats["w"] != "" {
		t.Fatalf("hors équipe, l'ancien ouvrier reste nu : %q", a.hats["w"])
	}
	a.setHat("w", "fedora")
	if a.hats["w"] != "fedora" {
		t.Fatalf("à la main, il prend son chapeau : %q", a.hats["w"])
	}
}

// Au clic droit, l'étiquette du clawd n'est jamais cachée en chemin (elle clignotait),
// pas plus qu'à un second clic droit sur lui, menu ouvert.
func TestRightClickKeepsTheTip(t *testing.T) {
	a, tip, _, t0 := hatApp(t)
	x, y := bodyPoint(a, 0)
	a.hover(x, y)
	if !tip.shown || a.tipView != a.views[0] {
		t.Fatal("le survol montre l'étiquette")
	}
	hides := tip.hides
	a.pointer(pointer{kind: pointerDown, right: true, x: x, y: y, gx: 500, gy: 500})
	a.pointer(pointer{kind: pointerDown, right: true, x: x, y: y, gx: 510, gy: 510})
	if a.menu == nil || !tip.shown || tip.hides != hides {
		t.Fatalf("menu %v, étiquette %v, cachée %d fois", a.menu != nil, tip.shown, tip.hides-hides)
	}
	_ = t0
}

// Chapeaux désactivés (hatsEnabled à false, comme en v0.1.13) : le menu n'a que
// « Terminer la session » et « Options », aucun chapeau n'est dessiné ni attribué (même
// sauvé, même avec le chapeau automatique coché), l'écart reste le classique ; le casque
// du chef, lui, est toujours là.
func TestHatsDisabled(t *testing.T) {
	a, _, menus, t0 := hatApp(t)
	a.setHat("a", "sombrero")
	a.prefs.AutoHat = true
	hatsEnabled = false
	x, y := bodyPoint(a, 0)
	a.openMenu(x, y, 500, 500, t0)
	items := menus[0].panel.items
	if len(items) != 2 || items[0].id != itemEnd || items[1].id != itemSettings {
		t.Fatalf("menu : %+v", items)
	}
	// « Options » est maintenant la deuxième ligne : le clic par identifiant va au bon endroit
	a.closeMenu()
	ls, _, _ := a.dress(a.views[0])
	if slices.ContainsFunc(ls, func(l avatar.Sprite) bool { return l.Image == a.equip.Hat("sombrero").Head.Image }) {
		t.Error("chapeau dessiné alors que les chapeaux sont désactivés")
	}
	a.store.Apply(session.Event{Session: "nouveau", Name: "Stop", Cwd: "nouveau"}, t0.Add(time.Second))
	a.update(t0.Add(time.Second))
	if _, ok := a.hats["nouveau"]; ok {
		t.Error("chapeau automatique attribué alors que les chapeaux sont désactivés")
	}
	a.update(t0.Add(2 * time.Second))
	if a.crowd != a.crowds[0] {
		t.Errorf("écart %d, attendu le classique %d", a.crowd.slot, a.crowds[0].slot)
	}
	a.teams.Create("t", "a")
	if w := a.equip.Worn(a.outfit("a")); w == nil || w.ID != equip.HelmetID {
		t.Error("le casque du chef ne dépend pas des chapeaux")
	}
}

// Le chapeau est dessiné dans la passe de derrière, avec le corps : la bulle, le panneau,
// la roche d'un voisin (passe de devant) passent par-dessus quand ils se croisent.
func TestHatIsBehindTheEffects(t *testing.T) {
	a, _, _, t0 := hatApp(t)
	a.setHat("a", "jester")
	a.store.Apply(session.Event{Session: "a", Name: "PermissionRequest", Tool: "Bash"}, t0.Add(time.Second))
	a.update(t0.Add(time.Second))
	i := slices.IndexFunc(a.views, func(v *view) bool { return v.sess.ID == "a" })
	ls, front := a.layoutParts(i, a.views[i])
	hat := a.equip.Hat("jester").Head.Image
	in := func(ps []placed) bool { return slices.ContainsFunc(ps, func(p placed) bool { return p.img == hat }) }
	if !in(ls[:front]) || in(ls[front:]) {
		t.Fatal("le chapeau va dans la passe de derrière")
	}
	if front == len(ls) {
		t.Fatal("en alerte, le panneau va dans la passe de devant")
	}
}

// Un clic simple attend le délai du double-clic avant de partir ; un second appui
// l'annule (le double-clic n'ouvre que les réglages, sans mettre le terminal en avant).
func TestSingleClickWaitsForDoubleClick(t *testing.T) {
	a, _, _, t0 := hatApp(t)
	a.pointer(pointer{kind: pointerDown, clicks: 1})
	a.pointer(pointer{kind: pointerUp, clicks: 1})
	if a.clickAt.IsZero() {
		t.Fatal("le clic simple doit attendre")
	}
	if wake := a.pendingClick(time.Now()); wake != a.clickAt || a.clickAt.IsZero() {
		t.Fatal("avant le délai, rien ne part : réveil au délai")
	}
	a.pointer(pointer{kind: pointerDown, middle: true}) // un second appui
	if !a.clickAt.IsZero() {
		t.Fatal("un second appui annule le clic en attente")
	}
	a.pointer(pointer{kind: pointerDown, clicks: 1})
	a.pointer(pointer{kind: pointerUp, clicks: 1})
	if wake := a.pendingClick(a.clickAt.Add(time.Millisecond)); !wake.IsZero() || !a.clickAt.IsZero() {
		t.Fatal("le délai passé, le clic part")
	}
	_ = t0
}

// Pour regarder les chapeaux sur l'île : PEONS_HATS_PNG=<dossier> go test ./cmd/peons
// -run TestRenderHatsScene. La démo -hats (un clawd par chapeau, poses variées), puis
// quelques secondes plus tard, endormis (chapeau posé au sol).
func TestRenderHatsScene(t *testing.T) {
	dir := os.Getenv("PEONS_HATS_PNG")
	if dir == "" {
		t.Skip("PEONS_HATS_PNG non défini")
	}
	t.Cleanup(removeDemoJournals)
	withHats(t)
	a := teamApp(t)
	t0 := time.Now()
	a.seedHatsDemo(t0)
	a.update(t0)
	shot := func(name string, now time.Time) {
		a.update(now)
		u := a.ui
		w, h := a.W/u, a.H/u
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		draw.Draw(img, img.Bounds(), image.NewUniform(color.NRGBA{0x9f, 0xc3, 0xdf, 0xff}), image.Point{}, draw.Src)
		f := a.frameFor(a.n)
		picks := make([]int, f.g.sections)
		for i := range picks {
			picks[i] = (i*7 + 3) % len(a.terr.Centers)
		}
		isl := a.terr.Build(picks)
		draw.Draw(img, isl.Bounds().Add(image.Pt(f.g.islandX, a.ground/u-a.terr.Feet)), isl, image.Point{}, draw.Over)
		layers, fronts := make([][]placed, len(a.views)), make([]int, len(a.views)) // deux passes, comme l'overlay
		for i := range a.views {
			layers[i], fronts[i] = a.layoutParts(i, a.views[i])
		}
		for pass := range 2 {
			for i := range a.views {
				ps := layers[i][:fronts[i]]
				if pass == 1 {
					ps = layers[i][fronts[i]:]
				}
				for _, p := range ps {
					draw.Draw(img, p.img.Bounds().Add(p.at.Div(u)), p.img, image.Point{}, draw.Over)
				}
			}
		}
		big := image.NewNRGBA(image.Rect(0, 0, w*4, h*4))
		for y := 0; y < h*4; y++ {
			for x := 0; x < w*4; x++ {
				big.SetNRGBA(x, y, img.NRGBAAt(x/4, y/4))
			}
		}
		out, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer out.Close()
		if err := png.Encode(out, big); err != nil {
			t.Fatal(err)
		}
		t.Logf("%s : écart %d", name, a.crowd.slot)
	}
	shot("chapeaux-demo.png", t0)
	for _, v := range a.views { // tous au minage : les sprites de minage, frame 0
		a.store.Apply(session.Event{Session: v.sess.ID, Name: "UserPromptSubmit"}, t0.Add(500*time.Millisecond))
	}
	shot("chapeaux-minage.png", t0.Add(500*time.Millisecond))
	for _, v := range a.views {
		a.store.Apply(session.Event{Session: v.sess.ID, Name: "Stop"}, t0.Add(time.Second))
	}
	a.cfg = mood.Config{HappyFor: time.Second, NeutralFor: time.Second, SadFor: time.Second, SleepFor: time.Hour, BenchFor: time.Hour}
	shot("chapeaux-sommeil.png", t0.Add(5*time.Second))
}
