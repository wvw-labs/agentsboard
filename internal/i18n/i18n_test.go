package i18n

import (
	"sort"
	"testing"
)

// Deutsche und englische Meldungstabelle müssen deckungsgleich sein —
// eine Sprache ohne Schlüssel zeigt sonst den Schlüsseltyp selbst.
func TestLanguageParity(t *testing.T) {
	var de, en []string
	for k := range messages["de"] {
		de = append(de, k)
	}
	for k := range messages["en"] {
		en = append(en, k)
	}
	sort.Strings(de)
	sort.Strings(en)
	byKey := map[string]string{}
	for _, k := range de {
		byKey[k] = messages["de"][k]
	}
	deSet := map[string]bool{}
	for _, k := range de {
		deSet[k] = true
	}
	for _, k := range en {
		if !deSet[k] {
			t.Errorf("Schlüssel %q nur in en", k)
		}
		delete(deSet, k)
	}
	for k := range deSet {
		t.Errorf("Schlüssel %q nur in de", k)
	}
	// Keine leeren Übersetzungen
	for k, v := range byKey {
		if v == "" {
			t.Errorf("leere deutsche Übersetzung für %q", k)
		}
	}
}

// Normalize bildet beliebige Eingaben auf de/en ab.
func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{"de": "de", "en": "en", "EN": "en", "fr": "de", "": "de"} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, erwartet %q", in, got, want)
		}
	}
}
