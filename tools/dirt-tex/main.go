// dirt-tex dessine la texture de terre du fond de la fenêtre de réglages
// (assets/ui/dirt.png) : 128×128 pixels d'art qui se raccordent sur leurs quatre bords,
// dans la palette de la terre de l'île (assets/terrain), plus un reflet pour les
// cailloux. La fenêtre l'agrandit et la floute (cmd/peons/backdrop.go) : ce qui
// compte ici, ce sont les taches de couleur, pas le détail au pixel. Grande et sans
// repère marqué (plaques douces sur trois échelles, cailloux et mouchetures rares) :
// la répétition ne se voit pas (15/12/2026 ; avant, 32×32, son motif se répétait
// cinq fois sur la largeur de la fenêtre).
//
//	go run ./tools/dirt-tex            # réécrit assets/ui/dirt.png
//	go run ./tools/dirt-tex autre.png  # ailleurs
package main

import (
	"image"
	"image/color"
	"image/png"
	"math/rand"
	"os"
)

const size = 128 // côté de la texture, en pixels d'art

// la terre de l'île, du plus clair au plus sombre, et le reflet des cailloux
var (
	light  = color.NRGBA{0x8d, 0x5e, 0x47, 0xff}
	mid    = color.NRGBA{0x77, 0x4c, 0x3e, 0xff}
	deep   = color.NRGBA{0x63, 0x3d, 0x36, 0xff}
	dark   = color.NRGBA{0x4a, 0x2c, 0x29, 0xff}
	gleam  = color.NRGBA{0xa3, 0x76, 0x5c, 0xff}
	colors = []color.NRGBA{light, mid, deep, dark, gleam}
)

func main() {
	out := "assets/ui/dirt.png"
	if len(os.Args) > 1 {
		out = os.Args[1]
	}
	f, err := os.Create(out)
	if err != nil {
		panic(err)
	}
	if err := png.Encode(f, render()); err != nil {
		panic(err)
	}
	if err := f.Close(); err != nil {
		panic(err)
	}
}

// render dessine la texture ; toujours la même (graine fixe).
func render() *image.NRGBA {
	rng := rand.New(rand.NewSource(11))
	coarse, mid8, fine := noise(rng, 4), noise(rng, 8), noise(rng, 16)
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	set := func(x, y int, c color.NRGBA) { img.SetNRGBA(wrap(x), wrap(y), c) }

	// le fond : des plaques plus ou moins sombres sur trois échelles, avec un peu de grain ;
	// les extrêmes (très sombre, clair) plus rares que les tons du milieu
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			v := 0.45*coarse(x, y) + 0.35*mid8(x, y) + 0.20*fine(x, y) + (rng.Float64()-0.5)*0.12
			c := light
			switch {
			case v < 0.34:
				c = dark
			case v < 0.48:
				c = deep
			case v < 0.64:
				c = mid
			}
			set(x, y, c)
		}
	}
	// quelques mouchetures isolées, claires ou sombres
	for range 40 {
		c := dark
		if rng.Intn(2) == 0 {
			c = light
		}
		set(rng.Intn(size), rng.Intn(size), c)
	}
	// de rares cailloux : 2 à 3 pixels de large, 1 à 2 de haut, un reflet en haut à
	// gauche et une ombre dessous ; ceux du bord débordent de l'autre côté
	for range 6 {
		x, y := rng.Intn(size), rng.Intn(size)
		w, h := 2+rng.Intn(2), 1+rng.Intn(2)
		for dy := range h {
			for dx := range w {
				set(x+dx, y+dy, light)
			}
		}
		set(x, y, gleam)
		for dx := range w {
			set(x+dx, y+h, dark)
		}
	}
	return img
}

func wrap(v int) int { return (v%size + size) % size }

// noise : un bruit de valeurs lissé qui boucle sur la texture, cells cellules par côté.
func noise(rng *rand.Rand, cells int) func(x, y int) float64 {
	g := make([]float64, cells*cells)
	for i := range g {
		g[i] = rng.Float64()
	}
	at := func(i, j int) float64 { return g[(j%cells)*cells+i%cells] }
	cell := float64(size / cells)
	smooth := func(t float64) float64 { return t * t * (3 - 2*t) }
	return func(x, y int) float64 {
		fx, fy := float64(x)/cell, float64(y)/cell
		x0, y0 := int(fx), int(fy)
		tx, ty := smooth(fx-float64(x0)), smooth(fy-float64(y0))
		top := at(x0, y0) + (at(x0+1, y0)-at(x0, y0))*tx
		bottom := at(x0, y0+1) + (at(x0+1, y0+1)-at(x0, y0+1))*tx
		return top + (bottom-top)*ty
	}
}
