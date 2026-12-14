package main

import (
	"math/rand"
	"testing"

	"peons/assets"
	"peons/internal/avatar"
)

// assets/ui/dirt.png est celle que l'outil dessine aujourd'hui : si on retouche la
// palette ou le tirage sans relancer `go run ./tools/dirt-tex`, ce test le dit.
func TestAssetMatchesTheGenerator(t *testing.T) {
	got, err := avatar.LoadImage(assets.FS, "ui/dirt.png")
	if err != nil {
		t.Fatal(err)
	}
	want := render()
	if got.Rect.Size() != want.Rect.Size() || string(got.Pix) != string(want.Pix) {
		t.Fatal("assets/ui/dirt.png n'est pas à jour : relancer `go run ./tools/dirt-tex`")
	}
}

// Du pixel art plein (aucun pixel transparent ni à moitié), dans la palette de la
// terre de l'île, et toutes ses couleurs servent.
func TestDirtIsOpaqueAndInPalette(t *testing.T) {
	img := render()
	used := map[[4]uint8]bool{}
	allowed := map[[4]uint8]bool{}
	for _, c := range colors {
		allowed[[4]uint8{c.R, c.G, c.B, c.A}] = true
	}
	for i := 0; i < len(img.Pix); i += 4 {
		c := [4]uint8{img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3]}
		if !allowed[c] {
			t.Fatalf("couleur hors palette %v", c)
		}
		used[c] = true
	}
	if len(used) != len(colors) {
		t.Errorf("%d couleurs sur %d servent", len(used), len(colors))
	}
}

// Le bruit du fond boucle : la colonne qui suivrait la dernière est la première.
func TestNoiseWraps(t *testing.T) {
	for _, cells := range []int{4, 8, 16} {
		n := noise(rand.New(rand.NewSource(1)), cells)
		for y := 0; y < size; y++ {
			// x = size est la même cellule que x = 0 : le lissage doit y retomber
			if a, b := n(size, y), n(0, y); a != b {
				t.Fatalf("%d cellules : n(%d,%d)=%.4f, n(0,%d)=%.4f", cells, size, y, a, y, b)
			}
		}
	}
}
