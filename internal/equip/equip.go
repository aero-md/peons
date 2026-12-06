// Package equip habille les clawd d'une équipe (voir internal/team) : la pioche et le
// casque du chef au matériau de l'équipe. Hors équipe, rien ne change : les clawd gardent
// leur apparence classique.
//
// Ce qui a été dessiné et validé avec l'utilisateur (04-05/12/2026) :
//   - au minage, la pioche de l'effet mining_pickaxe prend les couleurs de l'équipe ;
//   - au repos (normal, alert, compacting), le clawd tient sa pioche dans la main droite
//     (le moignon gauche à l'écran), tête en bas, posée au sol. La pioche est la pioche
//     horizontale (pickaxe.png) tournée d'un quart de tour horaire et coupée. La main ne
//     bouge plus quand le corps respire ou s'écrase : elle reste sur le manche. Sa rangée
//     du bas passe derrière le manche, le reste devant ;
//   - endormi (sleeping, et le banc qui fait partie du sommeil), la même pioche est posée
//     à côté de lui ;
//   - le chef porte un casque de mineur à lampe (helmet.png de face, helmet_34.png de 3/4
//     au minage, lampe au-dessus des yeux) ; au compactage et pendant le sommeil, il le pose
//     au sol devant lui, en version 3/4.
//
// Les sprites sont dessinés dans la palette de la pioche (diamant) ; chaque équipe les
// recolore avec la sienne.
package equip

import (
	"fmt"
	"image"
	"image/color"
	"io/fs"

	"peons/internal/avatar"
	"peons/internal/team"
)

// Palette : contour, sombre, moyen, clair, reflet d'un matériau.
type Palette [5]color.NRGBA

func rgb(v uint32) color.NRGBA { return color.NRGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255} }

// Palettes, par couleur d'équipe. Le diamant est la palette des sprites eux-mêmes.
var Palettes = map[team.Color]Palette{
	team.Bois:      {rgb(0x2a1a0c), rgb(0x7a5428), rgb(0xa8803f), rgb(0xc9a25a), rgb(0xe6c983)},
	team.Cuivre:    {rgb(0x3d140c), rgb(0x9a3b2c), rgb(0xd9705a), rgb(0xf29a80), rgb(0xffd6c4)},
	team.Fer:       {rgb(0x24262b), rgb(0x6e737b), rgb(0xb4bac2), rgb(0xdde1e6), rgb(0xffffff)},
	team.Or:        {rgb(0x3a2405), rgb(0xb27a0c), rgb(0xebb623), rgb(0xf9d94a), rgb(0xfff5a8)},
	team.Diamant:   base,
	team.Netherite: {rgb(0x0d0a0c), rgb(0x2b2327), rgb(0x4b4046), rgb(0x6e6168), rgb(0xa3949c)},
}

// base : les tons de la tête de la pioche (et du casque) tels qu'ils sont dessinés.
var base = Palette{rgb(0x082520), rgb(0x0e3e35), rgb(0x27b098), rgb(0x2ac5aa), rgb(0x32e8c9)}

// Recolor remplace les tons de base par ceux de p ; le reste (manche, lampe) ne change pas.
func Recolor(src *image.NRGBA, p Palette) *image.NRGBA {
	dst := clone(src)
	b := src.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := src.NRGBAAt(x, y)
			if c.A == 0 {
				continue
			}
			for i, t := range base {
				if c.R == t.R && c.G == t.G && c.B == t.B {
					dst.SetNRGBA(x, y, color.NRGBA{p[i].R, p[i].G, p[i].B, c.A})
					break
				}
			}
		}
	}
	return dst
}

func clone(src *image.NRGBA) *image.NRGBA {
	dst := image.NewNRGBA(src.Bounds())
	copy(dst.Pix, src.Pix)
	return dst
}

// topWood : le pixel de bois du haut du manche de la pioche debout (H, plus sombre que le
// J de l'original), comme sur l'exemple retouché par l'utilisateur.
var topWood = rgb(0x483515)

// Standing fait la pioche debout, tête en bas, à partir de la pioche horizontale
// (pickaxe.png : 16×18, manche sur les rangées 11 bois et 12 contour, tête x 10..14) :
// un quart de tour horaire, puis coupée pour ne garder le manche qu'à partir de x = 3.
// 12×13 : colonne c = rangée 17-c de l'original, manche en colonnes 5 (contour) et 6 (bois).
func Standing(p *image.NRGBA) *image.NRGBA {
	const cropTop, w = 3, 12
	b := p.Bounds()
	ph := b.Dy()
	out := image.NewNRGBA(image.Rect(0, 0, w, b.Dx()-cropTop))
	for y := 0; y < out.Rect.Dy(); y++ {
		for x := 0; x < w; x++ {
			out.SetNRGBA(x, y, p.NRGBAAt(b.Min.X+y+cropTop, b.Min.Y+ph-1-x))
		}
	}
	out.SetNRGBA(6, 0, topWood)
	return out
}

// onGround : le casque de 3/4 avec un contour sous son bord, pour le poser au sol.
func onGround(side *image.NRGBA) *image.NRGBA {
	b := side.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()+1))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			out.SetNRGBA(x, y, side.NRGBAAt(b.Min.X+x, b.Min.Y+y))
		}
	}
	for x := 1; x < b.Dx()-1; x++ {
		out.SetNRGBA(x, b.Dy(), base[0])
	}
	return out
}

// Kit : l'équipement d'une couleur.
type Kit struct {
	Pick   []*image.NRGBA // frames de l'effet mining_pickaxe, recolorées
	Stand  *image.NRGBA   // pioche debout, tête en bas
	Helmet *image.NRGBA   // casque de face, sur la tête
	Side   *image.NRGBA   // casque de 3/4, sur la tête au minage
	Ground *image.NRGBA   // casque de 3/4 posé au sol
}

// Corps et réglages de position, en pixels d'art. Choisis avec l'utilisateur sur les
// maquettes ; à retoucher ici.
var (
	holdBodies = map[string]bool{"normal": true, "alert": true, "compacting": true}
	setBodies  = map[string]bool{"sleeping": true, "bench": true}
	// casque au sol : centre horizontal dans l'image du corps
	groundHelm = map[string]int{"compacting": 18, "sleeping": 17, "bench": 17}
	// casque de face sur la tête : bord gauche dans l'image du corps (tête x 6..25 ou 7..26)
	headX = map[string]int{"normal": 10, "compacting": 10, "alert": 11}
)

const (
	handMaxX = 4  // la main : ce qui, dans la frame 0, est à x ≤ 4 (le moignon gauche)
	holdX    = -2 // pioche tenue : bord gauche, la tête juste sous la main
	setX     = -3 // pioche posée à côté du dormeur
	setUp    = 12 // pioche posée : son haut, en pixels au-dessus de la ligne du sol
	lampCol  = 8  // casque de 3/4 : la lampe en colonnes 7-8, centrée sous Eyes.X-0,5
	miningFX = "mining_pickaxe"
)

// hold : la main d'un corps qui tient sa pioche, figée sur sa place dans la frame 0.
type hold struct {
	hand, front *image.NRGBA // la main entière, et sans sa rangée du bas (qui passe derrière le manche)
	top         int          // première rangée de la main
	h0          int          // hauteur de la frame 0 (la main est calée sur le sol)
}

// Set : l'équipement de toutes les couleurs pour un personnage.
type Set struct {
	char   *avatar.Character
	kits   map[team.Color]*Kit
	pickOf map[*image.NRGBA]int          // image de la pioche de minage → sa frame
	holds  map[string]*hold              // par corps qui tient la pioche
	noHand map[*image.NRGBA]*image.NRGBA // frame de corps sans la main
	tops   map[*image.NRGBA]int          // rangée du haut de la tête, par image de corps
}

// Load prépare l'équipement : la pioche de l'effet mining_pickaxe, les casques
// fx/helmet.png et fx/helmet_34.png, les mains des corps qui tiennent la pioche.
func Load(fsys fs.FS, c *avatar.Character) (*Set, error) {
	fx, ok := c.FX[miningFX]
	if !ok || len(fx.Frames) == 0 {
		return nil, fmt.Errorf("effet %q introuvable", miningFX)
	}
	helmet, err := avatar.LoadImage(fsys, avatar.FXDir+"/helmet.png")
	if err != nil {
		return nil, err
	}
	side, err := avatar.LoadImage(fsys, avatar.FXDir+"/helmet_34.png")
	if err != nil {
		return nil, err
	}
	s := &Set{char: c, kits: map[team.Color]*Kit{}, pickOf: map[*image.NRGBA]int{},
		holds: map[string]*hold{}, noHand: map[*image.NRGBA]*image.NRGBA{}, tops: map[*image.NRGBA]int{}}
	for i, f := range fx.Frames {
		s.pickOf[f.Image] = i
	}
	stand, ground := Standing(fx.Frames[0].Image), onGround(side)
	for col, p := range Palettes {
		k := &Kit{Stand: Recolor(stand, p), Helmet: Recolor(helmet, p), Side: Recolor(side, p), Ground: Recolor(ground, p)}
		for _, f := range fx.Frames {
			k.Pick = append(k.Pick, Recolor(f.Image, p))
		}
		s.kits[col] = k
	}
	for name := range holdBodies {
		b, ok := c.Bodies[name]
		if !ok {
			continue
		}
		f0 := b.Frames[0].Image
		hand := leftPart(f0, true)
		top, bottom := opaqueRows(hand)
		if top < 0 {
			return nil, fmt.Errorf("corps %q : pas de main à x ≤ %d", name, handMaxX)
		}
		front := clone(hand)
		for x := 0; x < front.Rect.Dx(); x++ {
			front.SetNRGBA(front.Rect.Min.X+x, bottom, color.NRGBA{})
		}
		s.holds[name] = &hold{hand: hand, front: front, top: top - f0.Rect.Min.Y, h0: f0.Rect.Dy()}
		for _, fr := range b.Frames {
			s.noHand[fr.Image] = leftPart(fr.Image, false)
		}
	}
	return s, nil
}

// Kit donne l'équipement d'une couleur.
func (s *Set) Kit(c team.Color) *Kit { return s.kits[c] }

// leftPart garde (keep) ou retire la main : les pixels à x ≤ handMaxX.
func leftPart(src *image.NRGBA, keep bool) *image.NRGBA {
	dst := image.NewNRGBA(src.Bounds())
	b := src.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if (x-b.Min.X <= handMaxX) == keep {
				dst.SetNRGBA(x, y, src.NRGBAAt(x, y))
			}
		}
	}
	return dst
}

// opaqueRows : première et dernière rangées non vides (-1 : image vide).
func opaqueRows(img *image.NRGBA) (top, bottom int) {
	top, bottom = -1, -1
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if img.NRGBAAt(x, y).A > 0 {
				if top < 0 {
					top = y
				}
				bottom = y
				break
			}
		}
	}
	return
}

// headTop : la rangée de contour du haut de la tête, premier pixel opaque entre x 7 et
// 24 (hors moignons et bras levé de l'alerte), dans le repère de l'image du corps.
func (s *Set) headTop(img *image.NRGBA) int {
	if t, ok := s.tops[img]; ok {
		return t
	}
	t := 0
	b := img.Bounds()
scan:
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := 7; x <= 24 && b.Min.X+x < b.Max.X; x++ {
			if img.NRGBAAt(b.Min.X+x, y).A > 0 {
				t = y - b.Min.Y
				break scan
			}
		}
	}
	s.tops[img] = t
	return t
}

// Dress habille une pose pour un membre d'équipe. ls : les calques de la pose
// (avatar.Layers : corps, yeux, puis un calque par effet) ; frame : la frame du corps.
// Il rend les calques à dessiner dans l'ordre, positions relatives au coin haut-gauche
// du corps (le premier calque reste le corps), et l'indice du premier effet : les
// particules des sous-agents s'intercalent là, comme sans équipe. Couleur inconnue :
// les calques tels quels.
func (s *Set) Dress(body string, frame int, ls []avatar.Sprite, c team.Color, chief bool) (out []avatar.Sprite, fx int) {
	k := s.kits[c]
	b := s.char.Bodies[body]
	if k == nil || b == nil || len(ls) == 0 {
		nfx := 0
		if b != nil {
			nfx = len(b.FX)
		}
		return ls, max(0, len(ls)-nfx)
	}
	n := len(ls) - len(b.FX) // corps et yeux
	img := ls[0].Image
	h := img.Rect.Dy()
	out = make([]avatar.Sprite, 0, len(ls)+5)
	if hd, ok := s.holds[body]; ok {
		if nh := s.noHand[img]; nh != nil {
			out = append(out, avatar.Sprite{Image: nh, At: ls[0].At})
		} else {
			out = append(out, ls[0])
		}
		out = append(out, ls[1:n]...)
		dy := h - hd.h0 // la main et la pioche restent calées sur le sol de la frame 0
		out = append(out,
			avatar.Sprite{Image: hd.hand, At: image.Pt(0, dy)},
			avatar.Sprite{Image: k.Stand, At: image.Pt(holdX, hd.top+1+dy)},
			avatar.Sprite{Image: hd.front, At: image.Pt(0, dy)})
	} else {
		out = append(out, ls[:n]...)
		if setBodies[body] {
			out = append(out, avatar.Sprite{Image: k.Stand, At: image.Pt(setX, h-setUp)})
		}
	}
	_, onGround := groundHelm[body]
	if chief && !onGround {
		top := s.headTop(img)
		if body == "mining" && frame >= 0 && frame < len(b.Frames) && b.Frames[frame].Eyes != nil {
			out = append(out, avatar.Sprite{Image: k.Side, At: image.Pt(b.Frames[frame].Eyes.X-lampCol, top-k.Side.Rect.Dy()+1)})
		} else if x, ok := headX[body]; ok {
			out = append(out, avatar.Sprite{Image: k.Helmet, At: image.Pt(x, top-k.Helmet.Rect.Dy()+1)})
		}
	}
	fx = len(out)
	for _, l := range ls[n:] {
		if i, ok := s.pickOf[l.Image]; ok {
			l.Image = k.Pick[i]
		}
		out = append(out, l)
	}
	if chief && onGround {
		// devant lui : dessiné en dernier, son contour du bas sur la rangée sous les pieds
		g := k.Ground
		out = append(out, avatar.Sprite{Image: g, At: image.Pt(groundHelm[body]-g.Rect.Dx()/2, h-g.Rect.Dy()+1)})
	}
	return out, fx
}

// Spacing : l'écart entre deux clawd quand des équipes sont là. Comme sans équipe, rien
// ne se touche, sauf l'équipement et les éclats ou la chute de la roche du voisin : un
// contact d'un instant, accepté par l'utilisateur le 05/12/2026 plutôt que d'écarter tout
// le monde de 4 px.
func (s *Set) Spacing() int {
	extra := s.Extras()
	steady := append(s.char.Drawn(true), extra...)
	return max(s.char.Spacing(), avatar.Gap(steady, extra), avatar.Gap(extra, steady))
}

// Extras : tout ce que l'équipement peut dessiner en plus du personnage, toutes poses
// confondues, dans le repère d'avatar.Placed (x depuis le bord gauche du corps, y depuis
// la ligne du sol). De quoi écarter les clawd quand des équipes sont là.
func (s *Set) Extras() []avatar.Placed {
	var out []avatar.Placed
	for name, b := range s.char.Bodies {
		if !holdBodies[name] && !setBodies[name] && name != "mining" {
			continue
		}
		for f, fr := range b.Frames {
			ls, err := s.char.Layers(name, avatar.Pose{Body: f, FX: make([]int, len(b.FX))}, "neutral")
			if err != nil {
				continue
			}
			for _, chief := range []bool{false, true} {
				dressed, _ := s.Dress(name, f, ls, team.Diamant, chief)
				for _, l := range dressed[1:] { // le corps est déjà compté par le personnage
					out = append(out, avatar.Placed{Image: l.Image, At: l.At.Sub(image.Pt(0, fr.Image.Rect.Dy()))})
				}
			}
		}
	}
	return out
}
