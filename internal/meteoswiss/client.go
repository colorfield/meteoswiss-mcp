package meteoswiss

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

// DefaultBaseURL is the host of the federal geodata STAC API and its files.
const DefaultBaseURL = "https://data.geo.admin.ch"

// collection is the STAC collection of MeteoSwiss local forecasts.
const collection = "ch.meteoschweiz.ogd-local-forecasting"

// Fetcher is what a Service needs from MeteoSwiss; *Client implements it.
type Fetcher interface {
	LatestRun(ctx context.Context, params []string) (Run, error)
	Open(ctx context.Context, url string) (io.ReadCloser, error)
	PointsURL() string
}

// Run is a forecast run: its reference time and, for each parameter, the URL
// of its value file.
type Run struct {
	RefTime time.Time
	Files   map[string]string // parameter -> URL
}

// Client reads MeteoSwiss local forecasts from the STAC API.
type Client struct {
	BaseURL   string
	HTTP      *http.Client
	UserAgent string
}

// NewClient returns a Client for the production API. version goes into the
// User-Agent so MeteoSwiss can tell this tool's traffic apart.
func NewClient(version string) *Client {
	return &Client{
		BaseURL:   DefaultBaseURL,
		HTTP:      &http.Client{Timeout: 2 * time.Minute}, // hourly files are ~33 MB
		UserAgent: "meteoswiss-mcp/" + version + " (+https://github.com/colorfield/meteoswiss-mcp)",
	}
}

// PointsURL is the URL of the forecast points file.
func (c *Client) PointsURL() string {
	return c.BaseURL + "/" + collection + "/ogd-local-forecasting_meta_point.csv"
}

// Open starts downloading url. The caller must close the returned body.
func (c *Client) Open(ctx context.Context, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.UserAgent)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		resp.Body.Close()
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return resp.Body, nil
}

// stacItems is the part of a STAC items listing that LatestRun reads. Each
// item holds one UTC day of forecast runs; its assets are the value files.
type stacItems struct {
	Features []stacItem `json:"features"`
}

type stacItem struct {
	ID     string               `json:"id"`
	Assets map[string]stacAsset `json:"assets"`
}

type stacAsset struct {
	Href string `json:"href"`
}

// LatestRun returns the newest forecast run whose files exist for every one
// of params. Files of a run are published one by one, so the newest run may
// be incomplete; just after midnight UTC, the newest item may be empty.
func (c *Client) LatestRun(ctx context.Context, params []string) (Run, error) {
	// The collection keeps a handful of daily items, well under one page.
	body, err := c.Open(ctx, c.BaseURL+"/api/stac/v1/collections/"+collection+"/items?limit=100")
	if err != nil {
		return Run{}, fmt.Errorf("list forecast items: %w", err)
	}
	defer body.Close()

	var items stacItems
	if err := json.NewDecoder(body).Decode(&items); err != nil {
		return Run{}, fmt.Errorf("decode forecast items: %w", err)
	}

	// Item ids are YYYYMMDD-ch: newest first in reverse string order.
	slices.SortFunc(items.Features, func(a, b stacItem) int {
		return strings.Compare(b.ID, a.ID)
	})

	for _, item := range items.Features {
		runs := map[time.Time]map[string]string{} // reference time -> parameter -> URL
		for id, asset := range item.Assets {
			ref, param, ok := parseAssetID(id)
			if !ok {
				continue
			}
			if runs[ref] == nil {
				runs[ref] = map[string]string{}
			}
			runs[ref][param] = asset.Href
		}
		if run, ok := newestComplete(runs, params); ok {
			return run, nil
		}
	}
	return Run{}, fmt.Errorf("no complete forecast run with parameters %v", params)
}

// parseAssetID splits an asset id such as vnut12.lssw.202612041400.tre200px.csv
// into its reference time and parameter.
func parseAssetID(id string) (time.Time, string, bool) {
	parts := strings.Split(id, ".")
	if len(parts) != 5 || parts[4] != "csv" {
		return time.Time{}, "", false
	}
	ref, err := time.ParseInLocation(timestampLayout, parts[2], time.UTC)
	if err != nil {
		return time.Time{}, "", false
	}
	return ref, parts[3], true
}

func newestComplete(runs map[time.Time]map[string]string, params []string) (Run, bool) {
	var best Run
	for ref, files := range runs {
		if !hasAll(files, params) || ref.Before(best.RefTime) {
			continue
		}
		best = Run{RefTime: ref, Files: map[string]string{}}
		for _, p := range params {
			best.Files[p] = files[p]
		}
	}
	return best, !best.RefTime.IsZero()
}

func hasAll(files map[string]string, params []string) bool {
	for _, p := range params {
		if _, ok := files[p]; !ok {
			return false
		}
	}
	return true
}
