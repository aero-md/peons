// Package equip habille les clawd : la pioche et le casque du chef au matériau de leur
// équipe (voir internal/team), et les chapeaux choisis à la main (hats.go). Hors équipe et
// sans chapeau, rien ne change : les clawd gardent leur apparence classique.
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
//   - le chef porte un casque de mineur à lampe : un chapeau (hats/helmet) qu'on ne choisit
//     pas à la main, de face sur la tête, de 3/4 au minage (lampe au-dessus des yeux), posé
//     au sol devant lui au compactage et pendant le sommeil (version 3/4). Il passe devant
//     un chapeau choisi à la main, qui revient quand l'équipe n'est plus.
//
// La pioche et le casque sont dessinés dans la palette de la pioche (diamant) ; chaque
// équipe les recolore avec la sienne. Hors équipe, la pioche de minage prend la couleur
// du réglage « Pioche par défaut » (SetDefault, 22/12/2026), diamant si rien n'est choisi ;
// elle n'est toujours ni tenue ni posée au repos.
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

// Kit : l'équipement d'une couleur.
type Kit struct {
	Pick   []*image.NRGBA // frames de l'effet mining_pickaxe, recolorées
	Stand  *image.NRGBA   // pioche debout, tête en bas
	Helmet *Hat           // le casque du chef, recoloré
}

// Corps et réglages de position, en pixels d'art. Choisis avec l'utilisateur sur les
// maquettes ; à retoucher ici.
var (
	holdBodies = map[string]bool{"normal": true, "alert": true, "compacting": true}
	setBodies  = map[string]bool{"sleeping": true, "bench": true}
	// chapeau posé au sol (au compactage, le piston écrase la tête ; endormi, il l'a ôté) :
	// centre horizontal dans l'image du corps
	groundHat = map[string]int{"compacting": 18, "sleeping": 17, "bench": 17}
)

const (
	handMaxX = 4  // la main : ce qui, dans la frame 0, est à x ≤ 4 (le moignon gauche)
	holdX    = -2 // pioche tenue : bord gauche, la tête juste sous la main
	setX     = -3 // pioche posée à côté du dormeur
	setUp    = 12 // pioche posée : son haut, en pixels au-dessus de la ligne du sol
	miningFX = "mining_pickaxe"
)

// Outfit : ce que porte un clawd. Sans équipe ni chapeau, rien.
type Outfit struct {
	InTeam bool
	Team   team.Color // sa couleur d'équipe, si InTeam
	Chief  bool       // chef de son équipe : le casque, à la place du chapeau
	Hat    string     // le chapeau choisi à la main (identifiant), vide : aucun
}

// hold : la main d'un corps qui tient sa pioche, figée sur sa place dans la frame 0.
type hold struct {
	hand, front *image.NRGBA // la main entière, et sans sa rangée du bas (qui passe derrière le manche)
	top         int          // première rangée de la main
	h0          int          // hauteur de la frame 0 (la main est calée sur le sol)
}

// Set : l'équipement de toutes les couleurs et les chapeaux, pour un personnage.
type Set struct {
	char   *avatar.Character
	kits   map[team.Color]*Kit
	hats   map[string]*Hat               // tous les chapeaux, casque compris, par identifiant
	manual []*Hat                        // ceux qu'on choisit à la main, dans l'ordre du menu
	pickOf map[*image.NRGBA]int          // image de la pioche de minage → sa frame
	holds  map[string]*hold              // par corps qui tient la pioche
	noHand map[*image.NRGBA]*image.NRGBA // frame de corps sans la main
	tops   map[*image.NRGBA]int          // rangée du haut de la tête, par image de corps
	def    team.Color                    // la couleur de la pioche hors équipe
}

// SetDefault : la pioche de minage des clawd hors équipe est de couleur c (diamant : celle
// des sprites, sans recoloration). Une couleur inconnue est ignorée.
func (s *Set) SetDefault(c team.Color) {
	if s.kits[c] != nil {
		s.def = c
	}
}

// Default : la couleur de la pioche hors équipe.
func (s *Set) Default() team.Color { return s.def }

// Load prépare l'équipement : la pioche de l'effet mining_pickaxe, les chapeaux de
// hats/ (dont le casque du chef, hats/helmet), les mains des corps qui tiennent la pioche.
func Load(fsys fs.FS, c *avatar.Character) (*Set, error) {
	fx, ok := c.FX[miningFX]
	if !ok || len(fx.Frames) == 0 {
		return nil, fmt.Errorf("effet %q introuvable", miningFX)
	}
	hats, err := LoadHats(fsys)
	if err != nil {
		return nil, err
	}
	s := &Set{char: c, kits: map[team.Color]*Kit{}, hats: map[string]*Hat{}, pickOf: map[*image.NRGBA]int{},
		holds: map[string]*hold{}, noHand: map[*image.NRGBA]*image.NRGBA{}, tops: map[*image.NRGBA]int{}, def: team.Diamant}
	for _, h := range hats {
		s.hats[h.ID] = h
		if h.Manual {
			s.manual = append(s.manual, h)
		}
	}
	helmet := s.hats[HelmetID]
	if helmet == nil {
		return nil, fmt.Errorf("chapeau %q (casque du chef) introuvable", HelmetID)
	}
	for i, f := range fx.Frames {
		s.pickOf[f.Image] = i
	}
	stand := Standing(fx.Frames[0].Image)
	for col, p := range Palettes {
		k := &Kit{Stand: Recolor(stand, p), Helmet: helmet.recolor(p)}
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

// Worn : le chapeau que montre un clawd. Le chef porte le casque de son équipe, à la place
// du chapeau qu'il a peut-être ; sinon le chapeau choisi à la main, s'il existe. Nil : aucun.
func (s *Set) Worn(o Outfit) *Hat {
	if o.InTeam && o.Chief {
		if k := s.kits[o.Team]; k != nil {
			return k.Helmet
		}
	}
	if h := s.hats[o.Hat]; h != nil && h.Manual {
		return h
	}
	return nil
}

// Dress habille une pose. ls : les calques de la pose (avatar.Layers : corps, yeux, puis
// un calque par effet) ; frame : la frame du corps. Il rend les calques à dessiner dans
// l'ordre, positions relatives au coin haut-gauche du corps (le premier calque reste le
// corps), et l'indice du premier effet : les particules des sous-agents s'intercalent
// là, donc passent devant le chapeau. Sans équipe connue ni chapeau, pioche par défaut en
// diamant : les calques tels quels.
func (s *Set) Dress(body string, frame int, ls []avatar.Sprite, o Outfit) (out []avatar.Sprite, fx int) {
	var k *Kit // l'équipement d'équipe : pioche tenue ou posée, casque
	if o.InTeam {
		k = s.kits[o.Team]
	}
	pick := k // la pioche de minage
	if !o.InTeam && s.def != team.Diamant {
		pick = s.kits[s.def]
	}
	hat := s.Worn(o)
	b := s.char.Bodies[body]
	if k == nil && hat == nil && pick == nil || b == nil || len(ls) == 0 {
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
	if hd, ok := s.holds[body]; ok && k != nil {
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
		if setBodies[body] && k != nil {
			out = append(out, avatar.Sprite{Image: k.Stand, At: image.Pt(setX, h-setUp)})
		}
	}
	_, onGround := groundHat[body]
	if hat != nil && !onGround {
		// sur la tête : l'ancre du chapeau sur la rangée du haut de la tête, à l'aplomb des yeux
		v := hat.Head
		if body == "mining" {
			v = hat.MiningAt(frame)
		}
		if frame >= 0 && frame < len(b.Frames) && b.Frames[frame].Eyes != nil {
			at := image.Pt(b.Frames[frame].Eyes.X, s.headTop(img)).Sub(v.Anchor)
			out = append(out, avatar.Sprite{Image: v.Image, At: at})
		}
	}
	fx = len(out)
	for _, l := range ls[n:] {
		if i, ok := s.pickOf[l.Image]; ok && pick != nil {
			l.Image = pick.Pick[i]
		}
		out = append(out, l)
	}
	if hat != nil && onGround {
		// devant lui : dessiné en dernier, sa rangée du bas (un contour) sous les pieds
		g := hat.Ground.Image
		out = append(out, avatar.Sprite{Image: g, At: image.Pt(groundHat[body]-g.Rect.Dx()/2, h-g.Rect.Dy()+1)})
	}
	return out, fx
}

// Spacing : l'écart entre deux clawd quand des équipes sont là (pioches et casques).
// Comme sans équipement, rien ne se touche, sauf l'équipement et les éclats ou la chute de
// la roche du voisin : un contact d'un instant, accepté par l'utilisateur le 05/12/2026
// plutôt que d'écarter tout le monde de 4 px. Les chapeaux n'y comptent pas : un chapeau
// large peut frôler la bulle de sommeil ou le panneau du voisin, qui passent devant lui
// (accepté le 15/12/2026, voir cmd/peons layoutParts) ; seule la fenêtre s'agrandit pour
// les contenir (Extras).
func (s *Set) Spacing(teams bool) int {
	extra := s.Extras(teams, false)
	steady := append(s.char.Drawn(true), extra...)
	return max(s.char.Spacing(), avatar.Gap(steady, extra), avatar.Gap(extra, steady))
}

// Extras : tout ce que l'équipement peut dessiner en plus du personnage, toutes poses
// confondues, dans le repère d'avatar.Placed (x depuis le bord gauche du corps, y depuis
// la ligne du sol). teams : pioches et casques ; hats : chapeaux choisis à la main. De
// quoi écarter les clawd, et garder de la place au-dessus d'eux.
func (s *Set) Extras(teams, hats bool) []avatar.Placed {
	var outfits []Outfit
	if teams {
		outfits = append(outfits, Outfit{InTeam: true, Team: team.Diamant}, Outfit{InTeam: true, Team: team.Diamant, Chief: true})
	}
	if hats {
		for _, h := range s.manual {
			outfits = append(outfits, Outfit{Hat: h.ID})
		}
	}
	var out []avatar.Placed
	for name, b := range s.char.Bodies {
		for f, fr := range b.Frames {
			ls, err := s.char.Layers(name, avatar.Pose{Body: f, FX: make([]int, len(b.FX))}, "neutral")
			if err != nil {
				continue
			}
			for _, o := range outfits {
				dressed, _ := s.Dress(name, f, ls, o)
				for _, l := range dressed[1:] { // le corps est déjà compté par le personnage
					out = append(out, avatar.Placed{Image: l.Image, At: l.At.Sub(image.Pt(0, fr.Image.Rect.Dy()))})
				}
			}
		}
	}
	return out
}
