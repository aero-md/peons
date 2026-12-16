package main

import (
	"fmt"
	"image"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"peons/internal/session"
	"peons/internal/transcript"
)

// Le panneau « Paramètres avancés » des réglages : la fenêtre de contexte de chaque
// modèle, pour la jauge de l'étiquette. Le journal de Claude Code ne la donne pas
// (son modèle n'a jamais le « [1m] » du réglage) : elle vient d'un tableau des
// modèles connus (transcript.Known), qu'on corrige ici en tapant la valeur, et
// auquel on ajoute des modèles à la main.

// bornes d'une fenêtre saisie, en tokens
const (
	minWindow = 10_000
	maxWindow = 100_000_000
)

// parseWindow lit une fenêtre tapée : un nombre de tokens, en chiffres seuls (le champ
// n'accepte qu'eux). Faux s'il n'est pas plausible.
func parseWindow(text string) (int, bool) {
	if text == "" || strings.Trim(text, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.Atoi(text)
	if err != nil || n < minWindow || n > maxWindow {
		return 0, false
	}
	return n, true
}

// modelName : un identifiant de modèle tapé, ramené à sa forme canonique ; faux s'il
// ne ressemble pas à un identifiant.
var modelName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*[a-z0-9]$`)

func parseModel(text string) (string, bool) {
	m := transcript.Canonical(text)
	if !modelName.MatchString(m) || m == "claude" || len(m) > maxEditLen {
		return "", false
	}
	return m, true
}

// defaultWindow : la fenêtre d'un modèle canonique sans réglage manuel.
func defaultWindow(model string) int {
	if w, ok := transcript.KnownFor(model); ok {
		return w
	}
	return transcript.DefaultWindow
}

// fmtWindow : la fenêtre arrondie au millier inférieur. « 245K », « 999K » (pour
// 999 999), « 1M », « 1M2 » (1 200 000), « 1M25 », « 1M005 ».
func fmtWindow(n int) string {
	if n < 1_000_000 {
		return strconv.Itoa(n/1000) + "K"
	}
	s := strconv.Itoa(n/1_000_000) + "M"
	if k := n % 1_000_000 / 1000; k > 0 {
		s += strings.TrimRight(fmt.Sprintf("%03d", k), "0")
	}
	return s
}

// setContextWindow règle la fenêtre d'un modèle (forme canonique). Pour un modèle du
// tableau, revenir à sa valeur efface le réglage : il suivra le tableau s'il change.
// Un modèle hors du tableau garde son réglage, quelle que soit la valeur : c'est ce qui
// le fait figurer dans la liste.
func (a *app) setContextWindow(model string, w int) {
	if known, ok := transcript.KnownFor(model); ok && w == known {
		delete(a.prefs.ContextWindows, model)
	} else {
		if a.prefs.ContextWindows == nil {
			a.prefs.ContextWindows = map[string]int{}
		}
		a.prefs.ContextWindows[model] = w
	}
	a.applyContextWindows()
}

// removeModel retire un modèle de la liste : son réglage est effacé, et il est retenu
// comme retiré (même vu dans une session, il n'y revient pas). Peons le traite dès lors
// comme un modèle inconnu. Le rajouter (« + Ajouter un modèle ») le remet.
func (a *app) removeModel(model string) {
	delete(a.prefs.ContextWindows, model)
	if !slices.Contains(a.prefs.HiddenModels, model) {
		a.prefs.HiddenModels = append(a.prefs.HiddenModels, model)
	}
	a.applyContextWindows()
}

// restoreModel remet dans la liste un modèle retiré ; faux s'il ne l'était pas.
func (a *app) restoreModel(model string) bool {
	i := slices.Index(a.prefs.HiddenModels, model)
	if i < 0 {
		return false
	}
	a.prefs.HiddenModels = slices.Delete(a.prefs.HiddenModels, i, i+1)
	a.applyContextWindows()
	return true
}

func (a *app) applyContextWindows() {
	if len(a.prefs.ContextWindows) == 0 {
		a.prefs.ContextWindows = nil
	}
	if len(a.prefs.HiddenModels) == 0 {
		a.prefs.HiddenModels = nil
	}
	transcript.SetOverrides(a.prefs.ContextWindows)
	transcript.SetHidden(a.prefs.HiddenModels)
	a.savePrefs()
}

// toggleAdvanced replie ou déplie le panneau « Paramètres avancés » (retenu dans prefs.json).
func (a *app) toggleAdvanced() {
	a.prefs.AdvancedOpen = !a.prefs.AdvancedOpen
	a.savePrefs()
}

// seenModels : les modèles des sessions affichées.
func seenModels(all []*session.Session) []string {
	var out []string
	for _, sess := range all {
		if u, ok := sess.Context(); ok && u.Model != "" {
			out = append(out, u.Model)
		}
	}
	return out
}

// les champs de saisie du panneau
const (
	editAddModel = "ctx-add"     // le nom d'un modèle à ajouter
	editWindowOf = "ctx-window:" // + modèle : sa fenêtre
)

// maxWindowDigits : les chiffres de maxWindow, la plus longue saisie d'une fenêtre.
var maxWindowDigits = len(strconv.Itoa(maxWindow))

// editWindow ouvre la saisie de la fenêtre d'un modèle : le nombre exact de tokens, en
// chiffres seuls (groupés par trois à l'affichage), sélectionné.
func (s *settings) editWindow(model string) {
	s.beginEdit(editWindowOf+model, strconv.Itoa(transcript.WindowFor(model, 0)), true, func(text string) bool {
		w, ok := parseWindow(text)
		if ok {
			s.a.setContextWindow(model, w)
		}
		return ok
	})
	s.edit.digits = maxWindowDigits
}

// editNewModel ouvre la saisie d'un modèle à ajouter. Validé, il entre dans la liste
// (retiré, il y revient ; hors du tableau, à la fenêtre par défaut) et sa fenêtre est
// à saisir.
func (s *settings) editNewModel() {
	s.beginEdit(editAddModel, "claude-", false, func(text string) bool {
		m, ok := parseModel(text)
		if !ok {
			return false
		}
		s.a.restoreModel(m)
		if _, known := transcript.KnownFor(m); !known {
			if _, set := transcript.Overrides()[m]; !set {
				s.a.setContextWindow(m, transcript.DefaultWindow)
			}
		}
		s.editWindow(m)
		return true
	})
}

// shortModel : le nom affiché d'un modèle, sans le « claude- » commun à presque tous.
func shortModel(m string) string { return strings.TrimPrefix(m, "claude-") }

// ctxWindowInfo : la bulle de la pastille « i » du tableau.
const ctxWindowInfo = "Claude Code n'écrit pas la fenêtre de contexte dans son journal : la jauge de l'étiquette la prend ici. " +
	"Pour les modèles inconnus : 200K, puis 1M dès que l'usage dépasse 200K."

// mesures du tableau, en pixels d'art
const (
	ctxGap   = 16  // entre les deux colonnes
	ctxValW  = 64  // la valeur (bouton)
	ctxEditW = 100 // le champ qui la remplace pendant la saisie
	ctxX     = 18  // le × qui retire le modèle de la liste
	ctxRowH  = 22
)

// advanced dessine le panneau « Paramètres avancés », replié par défaut, et rend où
// commence la suite.
func (s *settings) advanced(y int, all []*session.Session) int {
	a := s.a
	panel, y := s.beginPanel(y)
	if !a.prefs.AdvancedOpen {
		return s.endPanel(panel, s.foldSection(y, "Paramètres avancés", true, a.toggleAdvanced))
	}
	y = s.foldSection(y, "Paramètres avancés", false, a.toggleAdvanced)
	x0, xr := s.p(setM), s.p(setW-setM)
	lw := s.text(x0, y, "Fenêtre de contexte par modèle", styleBody, colText)
	s.infoMark(image.Rect(x0, y, x0+lw, y+s.lineH(styleBody)-s.p(2)), y, ctxWindowInfo)
	y += s.lineH(styleBody) + s.p(4)

	// deux colonnes, rangées de gauche à droite ; la dernière case ajoute un modèle
	colW := (xr - x0 - s.p(ctxGap)) / 2
	rowH := s.p(ctxRowH)
	cell := s.lineH(styleBody) - s.p(2)
	overrides := transcript.Overrides()
	models := transcript.Listed(seenModels(all))
	for i := range len(models) + 1 {
		cx := x0 + (i%2)*(colW+s.p(ctxGap))
		row := image.Rect(cx, y+(i/2)*rowH, cx+colW, y+(i/2)*rowH+rowH-s.p(2))
		ty := row.Min.Y + (row.Dy()-cell)/2
		if i == len(models) { // la case « + Ajouter un modèle »
			if s.edit.key == editAddModel {
				s.field(row)
			} else {
				s.button(row, "+ Ajouter un modèle", s.editNewModel)
			}
			break
		}
		m := models[i]
		_, manual := overrides[m]
		xBox := image.Rect(row.Max.X-s.p(ctxX), row.Min.Y, row.Max.X, row.Max.Y)
		val := image.Rect(xBox.Min.X-s.p(4)-s.p(ctxValW), row.Min.Y, xBox.Min.X-s.p(4), row.Max.Y)
		nameCol := colMuted
		if manual {
			nameCol = colAccent
		}
		s.text(cx, ty, s.fit(shortModel(m), styleBody, val.Min.X-s.p(6)-cx), styleBody, nameCol)
		if s.edit.key == editWindowOf+m { // plus large que la valeur, vers la gauche : « 1 500 000 » y tient
			s.field(image.Rect(val.Max.X-s.p(ctxEditW), val.Min.Y, val.Max.X, val.Max.Y))
		} else {
			s.onClick(image.Rect(row.Min.X, row.Min.Y, val.Max.X, row.Max.Y), func() { s.editWindow(m) })
			s.button(val, fmtWindow(transcript.WindowFor(m, 0)), func() { s.editWindow(m) })
		}
		s.button(xBox, "×", func() { a.removeModel(m) })
	}
	y += (len(models)+2)/2*rowH + s.p(2)
	return s.endPanel(panel, y)
}
