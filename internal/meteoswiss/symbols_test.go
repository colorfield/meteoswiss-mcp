package meteoswiss

import (
	"strings"
	"testing"
)

func TestSymbolDescriptionCoversAllCodes(t *testing.T) {
	for _, base := range []int{0, 100} { // day 1-42, night 101-142
		for code := base + 1; code <= base+42; code++ {
			got := SymbolDescription(code)
			if got == "" || strings.HasPrefix(got, "unknown") {
				t.Errorf("SymbolDescription(%d) = %q, want a description", code, got)
			}
		}
	}
}

func TestSymbolDescriptionFaithfulToGerman(t *testing.T) {
	// The upstream description_en column says "snow" for code 133, whose
	// German text is "bewölkt, häufige Regenschauer" (rain showers).
	if got := SymbolDescription(133); strings.Contains(got, "snow") {
		t.Errorf("SymbolDescription(133) = %q, want rain showers, not snow", got)
	}
	for code := 1; code <= 142; code++ {
		if got := SymbolDescription(code); strings.Contains(got, "cloudly") {
			t.Errorf("SymbolDescription(%d) = %q, has the upstream typo 'cloudly'", code, got)
		}
	}
}

func TestSymbolDescriptionUnknown(t *testing.T) {
	if got := SymbolDescription(999); got != "unknown (code 999)" {
		t.Errorf("SymbolDescription(999) = %q, want %q", got, "unknown (code 999)")
	}
}
