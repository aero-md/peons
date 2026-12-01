package main

import (
	"image"
	"image/color"
	"testing"

	"peons/assets"
	"peons/internal/avatar"
)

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
	// le pixel blanc agrandi couvre (0,0)-(1,1) : son centre est entre 0 et 1, le flou
	// se répartit symétriquement de part et d'autre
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
	c := color.NRGBA{0x77, 0x4c, 0x3e, 0xff}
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

// La vraie texture se charge et se floute à la taille attendue.
func TestDirtBackdrop(t *testing.T) {
	tex, err := avatar.LoadImage(assets.FS, "ui/dirt.png")
	if err != nil {
		t.Fatal(err)
	}
	for k := 1; k <= 2; k++ {
		m := dirtScale * k
		out := blurTile(tex, m, dirtBlur*float64(m))
		if want := tex.Rect.Size().Mul(m); out.Rect.Size() != want {
			t.Errorf("k=%d : %v, attendu %v", k, out.Rect.Size(), want)
		}
	}
}
