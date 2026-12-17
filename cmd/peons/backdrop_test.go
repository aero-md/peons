package main

import (
	"image"
	"image/color"
	"testing"
)

// Le carreau d'herbe ne prend que le dessus des sections de l'île : ni transparence,
// ni bordure sombre, ni terre (des couleurs où le rouge l'emporte sur le vert). Chaque
// rang aligne toutes les variantes.
func TestLawnTile(t *testing.T) {
	tr := realTerrain(t)
	n, cw := len(tr.Centers), tr.CenterWidth()
	img := lawnTile(tr)
	if want := image.Rect(0, 0, n*cw, n*lawnRows); img.Rect != want {
		t.Fatalf("carreau %v, attendu %v", img.Rect, want)
	}
	border := color.NRGBA{0x39, 0x51, 0x27, 0xff} // le vert sombre de la bordure, sous l'herbe
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			c := img.NRGBAAt(x, y)
			if c.A != 0xff || c == border || c.R >= c.G {
				t.Fatalf("(%d, %d) : %v, pas de l'herbe", x, y, c)
			}
		}
	}
	for r := range n {
		seen := map[int]bool{}
		for i := range n {
			seen[(r+2*i)%n] = true
		}
		if n%2 == 1 && len(seen) != n {
			t.Errorf("rang %d : %d variantes sur %d", r, len(seen), n)
		}
	}
	for k := 1; k <= 2; k++ {
		if got, want := lawnBackdrop(tr, k).Rect.Size(), img.Rect.Size().Mul(lawnScale*k); got != want {
			t.Errorf("k=%d : fond %v, attendu %v", k, got, want)
		}
	}
}

// Le flou boucle : un point posé dans le coin bave autant de l'autre côté de chaque
// bord, si bien que le carreau flou se raccorde encore à lui-même.
func TestBlurWrapsAroundTheEdges(t *testing.T) {
	tex := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for i := range tex.Pix {
		tex.Pix[i] = 0xff
		if i%4 != 3 {
			tex.Pix[i] = 0
		}
	}
	tex.SetNRGBA(0, 0, color.NRGBA{0xff, 0xff, 0xff, 0xff})
	out := blurTile(tex, 2, 3)
	w := out.Rect.Dx()
	at := func(x, y int) uint8 { return out.Pix[out.PixOffset((x+w)%w, (y+w)%w)] }
	for d := 1; d <= 4; d++ {
		if at(1+d, 0) != at(-d, 0) || at(0, 1+d) != at(0, -d) {
			t.Fatalf("à %d px : %d à droite contre %d de l'autre côté du bord", d, at(1+d, 0), at(-d, 0))
		}
	}
	if at(w-1, 0) == 0 {
		t.Error("rien n'a bavé de l'autre côté du bord gauche")
	}
}

// Une texture unie le reste : le flou ne fonce ni n'éclaircit rien.
func TestBlurKeepsAFlatTextureFlat(t *testing.T) {
	tex := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	c := color.NRGBA{0x83, 0xb9, 0x41, 0xff}
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			tex.SetNRGBA(x, y, c)
		}
	}
	out := blurTile(tex, 3, 4)
	for i := 0; i < len(out.Pix); i += 4 {
		if got := (color.NRGBA{out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3]}); got != c {
			t.Fatalf("pixel %d : %v, attendu %v", i/4, got, c)
		}
	}
}
