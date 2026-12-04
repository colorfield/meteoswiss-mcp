package meteoswiss

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strconv"
	"sync"
)

// symbolsJSON maps MeteoSwiss pictogram codes (parameters jp2000d0 and
// jww003i0; 1-42 day, 101-142 night) to English descriptions.
//
// Source: the description_en_alt column of notebooks/icons/symbols.json in
// https://github.com/MeteoSwiss/opendata-localforecast-demos (BSD-3-Clause),
// whose texts come from the MeteoSwiss pictogram reference file. That column
// translates the official German texts faithfully, unlike description_en.
// MeteoSwiss pictogram graphics are proprietary and are not used here.
//
//go:embed symbols.json
var symbolsJSON []byte

// symbols decodes symbolsJSON once, on first use.
var symbols = sync.OnceValue(func() map[int]string {
	var raw map[string]string
	if err := json.Unmarshal(symbolsJSON, &raw); err != nil {
		panic(fmt.Sprintf("embedded symbols.json: %v", err)) // a build defect, caught by tests
	}
	out := make(map[int]string, len(raw))
	for code, desc := range raw {
		n, err := strconv.Atoi(code)
		if err != nil {
			panic(fmt.Sprintf("embedded symbols.json: code %q: %v", code, err))
		}
		out[n] = desc
	}
	return out
})

// SymbolDescription returns the English description of a MeteoSwiss pictogram
// code, e.g. 1 -> "sunny".
func SymbolDescription(code int) string {
	if desc, ok := symbols()[code]; ok {
		return desc
	}
	return fmt.Sprintf("unknown (code %d)", code)
}
