package main

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"peons/assets"
	"peons/internal/avatar"
	"peons/internal/mood"
	"peons/internal/prefs"
	"peons/internal/session"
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
	tex, err := avatar.LoadImage(assets.FS, "ui/dirt.png")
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
		m := dirtScale * k
		s.backdrop = toCanvas(blurTile(tex, m, dirtBlur*float64(m)), 1)
		s.W = s.p(setW)
		s.H = s.build(time.Now())
		s.canvas = image.NewRGBA(image.Rect(0, 0, s.W, s.H))
		s.paint(0)

		for _, o := range s.ops {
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
		for _, key := range []string{"scale", "tip", "island", "happy", "neutral", "sad"} {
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
	if tex, err := avatar.LoadImage(assets.FS, "ui/dirt.png"); err == nil {
		s.backdrop = toCanvas(blurTile(tex, dirtScale, dirtBlur*dirtScale), 1)
	}

	// fold : le texte du bouton ("−" ou "+") s'il y en a un, et s'il y a la ligne « État »
	fold := func() (label string, at image.Point, rows bool) {
		for _, o := range s.ops {
			if o.kind == opText && (o.text == "−" || o.text == "+") {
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
