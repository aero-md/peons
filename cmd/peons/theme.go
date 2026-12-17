package main

import (
	"image"
	"image/color"

	"peons/assets"
	"peons/internal/avatar"
)

// Les thèmes de la fenêtre de réglages, au choix dans « Affichage » (prefs.Theme) :
// l'herbe de l'île, en verts de sous-bois, ou sa terre, en bruns, sous un voile sombre.
// Un thème donne les couleurs de la fenêtre et son fond. useTheme recopie ses couleurs
// dans les colXxx que dessine settings.go : tout tourne sur le fil principal, une seule
// fenêtre de réglages à la fois.

type theme struct {
	key, label string // la valeur retenue dans prefs.json, le nom montré

	ink      color.NRGBA // contours, ombre du titre
	panel    color.NRGBA // fond des panneaux, translucide : le fond se devine derrière
	rim      color.NRGBA // reflet en haut des panneaux et des boutons
	rule     color.NRGBA // filets, bords des glissières et des cases, cadre
	well     color.NRGBA // creux des glissières et des cases
	text     color.NRGBA
	muted    color.NRGBA
	faint    color.NRGBA // ce qui est grisé
	accent   color.NRGBA // titres et valeurs
	button   color.NRGBA
	buttonHi color.NRGBA
	rowSel   color.NRGBA // la session choisie, l'option choisie d'une liste
	rowHover color.NRGBA
	track    color.NRGBA // rail de la barre de défilement
	thumb    color.NRGBA // son curseur, détouré de ink
	dim      color.NRGBA // voile posé sur le fond ; alpha nul : aucun

	plain    color.NRGBA                     // le fond uni, si le carreau manque
	backdrop func(a *app, k int) *image.RGBA // le carreau du fond, k pixels d'écran par pixel d'art ; nil : plain
}

var themeGrass = &theme{
	key: "herbe", label: "Herbe",
	ink:      color.NRGBA{0x14, 0x20, 0x10, 0xff},
	panel:    color.NRGBA{0x1d, 0x2b, 0x15, 0xd8},
	rim:      color.NRGBA{0x6f, 0x9a, 0x3c, 0x70},
	rule:     color.NRGBA{0x4e, 0x73, 0x30, 0xff},
	well:     color.NRGBA{0x12, 0x1c, 0x0d, 0xff},
	text:     color.NRGBA{0xee, 0xf3, 0xdc, 0xff},
	muted:    color.NRGBA{0xa7, 0xbb, 0x8a, 0xff},
	faint:    color.NRGBA{0x3e, 0x55, 0x30, 0xff},
	accent:   color.NRGBA{0xd9, 0xec, 0x84, 0xff}, // vert tendre
	button:   color.NRGBA{0x34, 0x50, 0x2a, 0xff},
	buttonHi: color.NRGBA{0x4e, 0x73, 0x30, 0xff},
	rowSel:   color.NRGBA{0x6f, 0x9a, 0x3c, 0x60},
	rowHover: color.NRGBA{0x6f, 0x9a, 0x3c, 0x30},
	track:    color.NRGBA{0x12, 0x1c, 0x0d, 0x99},
	thumb:    color.NRGBA{0xd9, 0xec, 0x84, 0xff}, // clair : détouré, il ne se perd pas dans l'herbe
	plain:    colLawn,
	backdrop: func(a *app, k int) *image.RGBA {
		if a == nil || a.terr == nil {
			return nil
		}
		return lawnBackdrop(a.terr, k)
	},
}

var themeDirt = &theme{
	key: "terre", label: "Terre",
	ink:      color.NRGBA{0x1f, 0x14, 0x15, 0xff},
	panel:    color.NRGBA{0x2e, 0x1f, 0x20, 0xd8},
	rim:      color.NRGBA{0x8d, 0x5e, 0x47, 0x70},
	rule:     color.NRGBA{0x77, 0x4c, 0x3e, 0xff},
	well:     color.NRGBA{0x1f, 0x14, 0x15, 0xff},
	text:     color.NRGBA{0xef, 0xdf, 0xd7, 0xff}, // le blanc des yeux du clawd
	muted:    color.NRGBA{0xb8, 0x96, 0x82, 0xff},
	faint:    color.NRGBA{0x63, 0x3d, 0x36, 0xff},
	accent:   color.NRGBA{0xf4, 0xa7, 0x7d, 0xff}, // l'orange clair du clawd
	button:   color.NRGBA{0x63, 0x3d, 0x36, 0xff},
	buttonHi: color.NRGBA{0x8d, 0x5e, 0x47, 0xff},
	rowSel:   color.NRGBA{0x8d, 0x5e, 0x47, 0x60},
	rowHover: color.NRGBA{0x8d, 0x5e, 0x47, 0x30},
	track:    color.NRGBA{0x1f, 0x14, 0x15, 0x99},
	thumb:    color.NRGBA{0x77, 0x4c, 0x3e, 0xff},
	dim:      color.NRGBA{0x0c, 0x06, 0x06, 0x70}, // la terre, assombrie
	plain:    color.NRGBA{0x4a, 0x2c, 0x29, 0xff}, // la terre la plus sombre
	backdrop: func(_ *app, k int) *image.RGBA {
		tex, err := avatar.LoadImage(assets.FS, "ui/dirt.png")
		if err != nil {
			logf("réglages : texture de terre : %v", err)
			return nil
		}
		m := dirtScale * k
		return toCanvas(blurTile(tex, m, dirtBlur*float64(m)), 1)
	},
}

// la terre du fond : assets/ui/dirt.png (voir tools/dirt-tex), agrandie et floutée
const (
	dirtScale = 3   // pixels d'art des réglages par pixel de la texture : la terre à l'échelle des clawd par défaut
	dirtBlur  = 1.8 // flou, en pixels de la texture (écart type)
)

// themes : dans l'ordre de la liste déroulante ; le premier est celui par défaut.
var themes = []*theme{themeGrass, themeDirt}

// themeIndex : la place du thème key dans themes ; un thème inconnu ou vide : le premier.
func themeIndex(key string) int {
	for i, t := range themes {
		if t.key == key {
			return i
		}
	}
	return 0
}

// themeLabels : les noms des thèmes, pour la liste déroulante.
func themeLabels() []string {
	out := make([]string, len(themes))
	for i, t := range themes {
		out[i] = t.label
	}
	return out
}

// useTheme fait de t le thème des couleurs dessinées.
func useTheme(t *theme) {
	colInk, colPanel, colRim, colRule, colWell = t.ink, t.panel, t.rim, t.rule, t.well
	colText, colMuted, colFaint, colAccent = t.text, t.muted, t.faint, t.accent
	colButton, colButtonHi, colRowSel, colRowHover = t.button, t.buttonHi, t.rowSel, t.rowHover
	colTrack, colThumb, colDim, colPlain = t.track, t.thumb, t.dim, t.plain
}

func init() { useTheme(themes[0]) }

// applyTheme habille la fenêtre du thème choisi dans les préférences : ses couleurs et
// son fond, refait à l'échelle de la fenêtre. Tout est à redessiner.
func (s *settings) applyTheme() {
	t := themes[themeIndex(s.a.prefs.Theme)]
	useTheme(t)
	s.backdrop = t.backdrop(s.a, s.k)
	s.prev = nil
}

// setTheme choisit le thème de la fenêtre de réglages (retenu dans prefs.json) et
// l'applique tout de suite si elle est ouverte.
func (a *app) setTheme(key string) {
	a.prefs.Theme = key
	a.savePrefs()
	if a.set != nil {
		a.set.applyTheme()
	}
}
