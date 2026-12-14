package main

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"peons/assets"
	"peons/internal/avatar"
	"peons/internal/equip"
)

// samplePanels : le menu (« Terminer » en attente de confirmation, « Chapeau » survolé) et
// le sous-menu des chapeaux (le deuxième porté, le quatrième survolé).
func samplePanels(t *testing.T, scale float64) (menuPanel, menuPanel) {
	t.Helper()
	c, err := avatar.Load(assets.FS, "characters/clawd")
	if err != nil {
		t.Fatal(err)
	}
	kit, err := equip.Load(assets.FS, c)
	if err != nil {
		t.Fatal(err)
	}
	main := menuPanel{items: []menuItem{{label: "Confirmer ?", danger: true}, {label: "Chapeau", submenu: true}}, hover: 1, scale: scale}
	sub := menuPanel{items: []menuItem{{label: "Aucun"}}, hover: 4, scale: scale}
	for i, h := range kit.Hats() {
		sub.items = append(sub.items, menuItem{label: h.Name, checked: i == 1, disabled: i == 1})
	}
	return main, sub
}

// Les lignes se suivent sans se chevaucher, toutes de même hauteur, dans la fenêtre ; à
// chaque pas de taille le menu grandit. Le fond n'est jamais tout à fait transparent (la
// fenêtre doit recevoir la souris partout).
func TestMenuLayout(t *testing.T) {
	var prev image.Point
	for s := minTipSize; s <= maxTipSize; s += tipStep {
		main, sub := samplePanels(t, s)
		for _, acrylic := range []bool{false, true} {
			for _, p := range []menuPanel{main, sub} {
				m := layeredMenu{acrylic: acrylic}
				face, err := m.loadFace(s)
				if err != nil {
					t.Fatal(err)
				}
				m.compose(p, face, tipUnits{s})
				if len(m.rows) != len(p.items) {
					t.Fatalf("%v : %d lignes pour %d entrées", s, len(m.rows), len(p.items))
				}
				for i, r := range m.rows {
					if !r.In(m.img.Rect) || r.Dy() != m.rows[0].Dy() || i > 0 && r.Min.Y != m.rows[i-1].Max.Y {
						t.Fatalf("%v : ligne %d en %v (fenêtre %v)", s, i, r, m.img.Rect)
					}
				}
				for i := 3; i < len(m.img.Pix); i += 4 {
					if m.img.Pix[i] == 0 {
						t.Fatalf("%v, acrylique %v : un pixel transparent laisserait passer le clic", s, acrylic)
					}
				}
				if len(p.items) > 3 && !acrylic {
					if size := m.img.Rect.Size(); size.X <= prev.X || size.Y <= prev.Y {
						t.Errorf("%s : %v, pas plus grand que le palier d'avant (%v)", fmtTipSize(s), size, prev)
					} else {
						prev = size
					}
				}
				m.Destroy()
			}
		}
	}
}

// Pour regarder le menu : PEONS_MENU_PNG=<dossier> go test ./cmd/peons -run TestRenderMenu.
func TestRenderMenu(t *testing.T) {
	dir := os.Getenv("PEONS_MENU_PNG")
	if dir == "" {
		t.Skip("PEONS_MENU_PNG non défini")
	}
	for _, s := range []float64{1, 1.5, 2} {
		main, sub := samplePanels(t, s)
		for name, p := range map[string]menuPanel{"menu": main, "chapeaux": sub} {
			m := layeredMenu{}
			face, err := m.loadFace(s)
			if err != nil {
				t.Fatal(err)
			}
			m.compose(p, face, tipUnits{s})
			out, err := os.Create(filepath.Join(dir, name+"-"+fmtTipSize(s)+".png"))
			if err != nil {
				t.Fatal(err)
			}
			png.Encode(out, m.img)
			out.Close()
			m.Destroy()
		}
	}
}
