//go:build integration

// Live tests against the MeteoSwiss open data API. They download real files
// (one 33 MB freezing level file), so they only run on demand:
//
//	go test -tags=integration ./internal/meteoswiss/ -run TestLive
package meteoswiss

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestLiveForecast(t *testing.T) {
	s := NewService(NewClient("test"), time.Now)

	res, err := s.Forecast(context.Background(), "8001", 3)
	if err != nil {
		t.Fatalf("Forecast: %v", err)
	}
	if res.Location == nil || res.Location.Name != "Zürich" {
		t.Fatalf("Location = %+v, want Zürich", res.Location)
	}
	if len(res.Days) != 3 || res.Days[0].MaxTempC == nil {
		t.Errorf("Days = %+v, want 3 days with a max temperature", res.Days)
	}
	day, _ := json.Marshal(res.Days[0])
	t.Logf("run %s: %s", res.ForecastRun, day)
}

func TestLiveFreezingLevel(t *testing.T) {
	s := NewService(NewClient("test"), time.Now)

	res, err := s.FreezingLevel(context.Background(), "8001", 1)
	if err != nil {
		t.Fatalf("FreezingLevel: %v", err)
	}
	if len(res.Days) == 0 || len(res.Days[0].Samples) == 0 {
		t.Errorf("Days = %+v, want at least one sample", res.Days)
	}
}
