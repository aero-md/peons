package main

import "peons/internal/team"

// La pioche par défaut (réglage « Pioche par défaut » d'Affichage, prefs.Pickaxe, 22/12/2026) :
// le matériau de la pioche des clawd hors équipe, au minage. Les nouvelles équipes
// l'évitent tant qu'il reste d'autres couleurs (team.Registry.SetDefault) ; le diamant,
// pioche classique, devient alors une couleur d'équipe comme les autres. Les équipes déjà
// là gardent la leur.

// pickaxes : les matériaux, dans l'ordre de la liste déroulante (du plus humble au plus
// rare) ; le diamant est celui par défaut.
var pickaxes = []struct {
	color team.Color
	label string
}{
	{team.Bois, "Bois"},
	{team.Cuivre, "Cuivre"},
	{team.Fer, "Fer"},
	{team.Or, "Or"},
	{team.Diamant, "Diamant"},
	{team.Netherite, "Netherite"},
}

// pickaxeColor : le matériau choisi dans les préférences ; vide ou inconnu : le diamant.
func pickaxeColor(name string) team.Color {
	if c, ok := team.ParseColor(name); ok {
		return c
	}
	return team.Diamant
}

// pickaxeIndex : la place de c dans pickaxes.
func pickaxeIndex(c team.Color) int {
	for i, p := range pickaxes {
		if p.color == c {
			return i
		}
	}
	return 0
}

// pickaxeLabels : les noms des matériaux, pour la liste déroulante.
func pickaxeLabels() []string {
	out := make([]string, len(pickaxes))
	for i, p := range pickaxes {
		out[i] = p.label
	}
	return out
}

// applyPickaxe passe le matériau des préférences à l'équipement et aux équipes.
func (a *app) applyPickaxe() {
	c := pickaxeColor(a.prefs.Pickaxe)
	if a.equip != nil {
		a.equip.SetDefault(c)
	}
	if a.teams != nil {
		a.teams.SetDefault(c)
	}
}

// setPickaxe choisit le matériau de la pioche hors équipe (retenu dans prefs.json) ; les
// clawd hors équipe qui minent le prennent tout de suite.
func (a *app) setPickaxe(c team.Color) {
	a.prefs.Pickaxe = ""
	if c != team.Diamant {
		a.prefs.Pickaxe = c.String()
	}
	a.savePrefs()
	a.applyPickaxe()
	a.dirty = true
}
