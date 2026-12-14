// Package assets embarque le personnage (corps, yeux), les effets (fx), les chapeaux
// (hats), le terrain (l'île), la texture de la fenêtre de réglages (ui) et la police des
// étiquettes dans le binaire.
package assets

import "embed"

//go:embed characters/clawd fx hats terrain ui PxPlus_IBM_EGA_8x14.ttf
var FS embed.FS
