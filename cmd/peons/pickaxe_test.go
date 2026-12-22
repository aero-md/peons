package main

import (
	"image"
	"testing"
	"time"

	"peons/internal/mood"
	"peons/internal/prefs"
	"peons/internal/team"
)

// La liste « Pioche par défaut » d'Affichage : le diamant par défaut ; un clic la déroule,
// un clic sur « Or » le choisit.
func TestPickaxeSelect(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Cleanup(func() { useTheme(themes[0]) })
	a := teamApp(t)
	a.cfg, a.tipSize = mood.DefaultConfig, 1
	s := &settings{a: a, k: 1}
	if err := s.loadFaces(); err != nil {
		t.Fatal(err)
	}
	defer s.closeFaces()
	a.set = s
	s.W = s.p(setW)
	s.applyTheme()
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
	s.build(time.Now())
	cur, ok := find("Diamant")
	if !ok {
		t.Fatal("la case de la pioche ne montre pas « Diamant »")
	}
	click(cur.Add(image.Pt(2, 2)))
	or, ok := find("Or")
	if s.dropKey != "pickaxe" || !ok {
		t.Fatalf("après un clic : liste %q, « Or » visible %v", s.dropKey, ok)
	}
	s.H = s.build(time.Now())
	s.build(time.Now())
	s.canvas = image.NewRGBA(image.Rect(0, 0, s.W, s.H))
	s.paint(0)
	savePreview(t, s, "settings-pickaxe-open.png")
	click(or.Add(image.Pt(2, 2)))
	if a.prefs.Pickaxe != "or" || a.equip.Default() != team.Or {
		t.Fatalf("après « Or » : %q, %v", a.prefs.Pickaxe, a.equip.Default())
	}
	if _, ok := find("Or"); !ok {
		t.Error("la case doit montrer « Or »")
	}
}

// « Pioche par défaut » : retenue dans prefs.json (vide pour le diamant), passée à
// l'équipement et aux équipes, qui l'évitent ; le diamant devient alors une couleur d'équipe.
func TestSetPickaxe(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	a := teamApp(t)
	a.teams = team.New(func(n int) int { return n - 1 }) // la dernière libre
	a.applyPickaxe()
	if a.equip.Default() != team.Diamant {
		t.Fatalf("sans réglage : %v, diamant attendu", a.equip.Default())
	}
	a.setPickaxe(team.Netherite)
	if saved, ok := prefs.Load(); !ok || saved.Pickaxe != "netherite" {
		t.Fatalf("prefs.json : %q", saved.Pickaxe)
	}
	if a.equip.Default() != team.Netherite {
		t.Fatalf("équipement : %v", a.equip.Default())
	}
	if c := a.teams.Create("t", "chef").Color; c != team.Diamant {
		t.Fatalf("1re équipe, dernière libre hors netherite : %v, diamant attendu", c)
	}
	a.setPickaxe(team.Diamant)
	if a.prefs.Pickaxe != "" || a.equip.Default() != team.Diamant {
		t.Fatalf("retour au diamant : %q, %v", a.prefs.Pickaxe, a.equip.Default())
	}
	if pickaxeColor("inconnu") != team.Diamant || pickaxeIndex(team.Diamant) >= len(pickaxes) {
		t.Fatal("un matériau inconnu doit donner le diamant")
	}
}
