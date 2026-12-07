package main

import (
	"image"
	"testing"
)

func TestClampTo(t *testing.T) {
	// zone utilisable : un écran 1920×1080 dont la barre des tâches occupe 48 px à gauche
	// et 40 px en haut (elle n'est pas forcément en bas)
	area := image.Rect(48, 40, 1920, 1080)
	tests := []struct {
		name string
		x, y int
		want image.Point
	}{
		{"déjà visible", 500, 300, image.Pt(500, 300)},
		{"sous la barre à gauche", 10, 300, image.Pt(48, 300)},
		{"sous la barre en haut", 500, 0, image.Pt(500, 40)},
		{"trop à droite", 1900, 300, image.Pt(1920-200, 300)},
		{"trop bas", 500, 1070, image.Pt(500, 1080-100)},
		{"hors écran, coin", -500, -500, image.Pt(48, 40)},
		{"collé au bord", 48, 40, image.Pt(48, 40)},
		{"au bord opposé", 1720, 980, image.Pt(1720, 980)},
	}
	for _, tt := range tests {
		if got := clampTo(image.Rect(tt.x, tt.y, tt.x+200, tt.y+100), area); got != tt.want {
			t.Errorf("%s : %v, attendu %v", tt.name, got, tt.want)
		}
	}
	// plus grande que la zone : le coin haut-gauche reste visible
	if got := clampTo(image.Rect(900, 900, 900+3000, 900+2000), area); got != area.Min {
		t.Errorf("fenêtre trop grande : %v, attendu %v", got, area.Min)
	}
}

// L'échelle descend juste assez pour que la fenêtre tienne en largeur, jamais sous
// minScale, jamais au-dessus de celle voulue.
func TestScaleFor(t *testing.T) {
	tests := []struct {
		name          string
		want, w, room int
		wantScale     int
	}{
		{"tient à l'échelle voulue", 3, 332, 1920, 3},
		{"8 clawd à 8× sur 1920 : 5×", 8, 332, 1920, 5},
		{"pile la largeur", 3, 640, 1920, 3},
		{"un pixel de trop", 3, 640, 1919, 2},
		{"tient tout juste à 1×", 3, 1910, 1920, 1},
		{"même 1× déborde : 1× quand même", 3, 1932, 1920, minScale},
		{"plus de place ne dépasse pas celle voulue", 2, 100, 3840, 2},
		{"largeur inconnue", 4, 0, 1920, 4},
	}
	for _, tt := range tests {
		if got := scaleFor(tt.want, tt.w, tt.room); got != tt.wantScale {
			t.Errorf("%s : %d×, attendu %d×", tt.name, got, tt.wantScale)
		}
	}
	for want := minScale; want <= maxScale; want++ {
		for w := 1; w <= 2000; w += 37 {
			u := scaleFor(want, w, 1920)
			if u < minScale || u > want || (u > minScale && u*w > 1920) || (u < want && (u+1)*w <= 1920) {
				t.Fatalf("scaleFor(%d, %d, 1920) = %d", want, w, u)
			}
		}
	}
}
