package main

import (
	"image"
	"math"
)

// Le fond de la fenêtre de réglages : la terre de l'île (assets/ui/dirt.png, voir
// tools/dirt-tex) vue floue, derrière des panneaux. La texture est agrandie au pixel
// près puis floutée en bouclant sur ses bords : le carreau flou se raccorde encore à
// lui-même et se répète sur toute la fenêtre sans couture.

const (
	dirtScale = 3   // pixels d'art des réglages par pixel de la texture : la terre à l'échelle des clawd par défaut
	dirtBlur  = 1.4 // flou, en pixels de la texture (écart type)
)

// blurTile agrandit tex m fois (au plus proche voisin) puis la floute d'un écart type
// de sigma pixels de la texture agrandie, en bouclant sur les bords. Trois passes de
// flou en boîte, horizontales puis verticales, approchent un flou gaussien.
func blurTile(tex *image.NRGBA, m int, sigma float64) *image.NRGBA {
	b := tex.Bounds()
	w, h := b.Dx()*m, b.Dy()*m
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			copy(out.Pix[out.PixOffset(x, y):][:4], tex.Pix[tex.PixOffset(b.Min.X+x/m, b.Min.Y+y/m):][:4])
		}
	}
	r := boxRadius(sigma)
	if r == 0 {
		return out
	}
	line := make([]int, 4*max(w, h))
	for range 3 {
		for y := 0; y < h; y++ {
			boxPass(out.Pix[y*out.Stride:], 4, w, r, line)
		}
		for x := 0; x < w; x++ {
			boxPass(out.Pix[4*x:], out.Stride, h, r, line)
		}
	}
	return out
}

// boxRadius : le rayon des trois flous en boîte dont l'enchaînement a un écart type sigma.
func boxRadius(sigma float64) int {
	width := math.Sqrt(4*sigma*sigma + 1) // σ² = 3·(largeur² − 1)/12
	return max(0, int(math.Round((width-1)/2)))
}

// boxPass floute n pixels RGBA espacés de stride octets par une moyenne glissante de
// 2r+1 pixels, en bouclant ; tmp sert de copie de travail (au moins 4n entiers).
func boxPass(pix []byte, stride, n, r int, tmp []int) {
	for i := 0; i < n; i++ {
		copy4(tmp[4*i:], pix[i*stride:])
	}
	span := 2*r + 1
	var sum [4]int
	for k := -r; k <= r; k++ {
		j := 4 * (((k % n) + n) % n)
		for c := range 4 {
			sum[c] += tmp[j+c]
		}
	}
	for i := 0; i < n; i++ {
		o := pix[i*stride:]
		for c := range 4 {
			o[c] = byte((sum[c] + span/2) / span)
		}
		in, out := 4*((i+r+1)%n), 4*(((i-r)%n+n)%n)
		for c := range 4 {
			sum[c] += tmp[in+c] - tmp[out+c]
		}
	}
}

func copy4(dst []int, src []byte) {
	dst[0], dst[1], dst[2], dst[3] = int(src[0]), int(src[1]), int(src[2]), int(src[3])
}
