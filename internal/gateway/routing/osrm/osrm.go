// Package osrm asks an OSRM server for the way along OpenStreetMap roads.
package osrm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/routing"
)

var _ routing.Router = (*Router)(nil)

// maxOffRoad is how far, in metres, a place may be from the roads the server knows.
const maxOffRoad = 2000

type Router struct {
	url  string
	http *http.Client
}

// New uses the server at baseURL, such as http://localhost:5001.
func New(baseURL string) *Router {
	return &Router{url: strings.TrimRight(baseURL, "/"), http: &http.Client{Timeout: 5 * time.Second}}
}

type answer struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	// Waypoints are the places moved onto a road, by Distance metres.
	Waypoints []struct {
		Distance float64 `json:"distance"`
	} `json:"waypoints"`
	Routes []struct {
		Distance float64 `json:"distance"`
		Duration float64 `json:"duration"`
		Geometry struct {
			Coordinates [][2]float64 `json:"coordinates"`
		} `json:"geometry"`
		Legs []struct {
			Distance float64 `json:"distance"`
			Duration float64 `json:"duration"`
		} `json:"legs"`
	} `json:"routes"`
}

func (r *Router) Route(ctx context.Context, points []entity.Point) (*entity.Route, error) {
	at := make([]string, len(points))
	for i, p := range points {
		at[i] = strconv.FormatFloat(p.Longitude, 'f', 6, 64) + "," + strconv.FormatFloat(p.Latitude, 'f', 6, 64)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		r.url+"/route/v1/driving/"+strings.Join(at, ";")+"?overview=full&geometries=geojson&steps=false", nil)
	if err != nil {
		return nil, fmt.Errorf("osrm: request: %w", err)
	}
	req.Header.Set("User-Agent", "sa-ecommerce")
	resp, err := r.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("osrm: %w", err)
	}
	defer resp.Body.Close()
	var a answer
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&a); err != nil {
		return nil, fmt.Errorf("osrm %d: %w", resp.StatusCode, err)
	}
	// NoSegment: a place outside the roads this server knows.
	if a.Code == "NoRoute" || a.Code == "NoSegment" {
		return nil, fmt.Errorf("%w: osrm %s", routing.ErrNoRoute, a.Code)
	}
	if a.Code != "Ok" || len(a.Routes) == 0 || len(a.Routes[0].Legs) != len(points)-1 {
		return nil, fmt.Errorf("osrm %d: %s %s", resp.StatusCode, a.Code, a.Message)
	}
	// OSRM takes the nearest road it knows, however far: from another city the
	// way would start at the edge of its map.
	for _, w := range a.Waypoints {
		if w.Distance > maxOffRoad {
			return nil, fmt.Errorf("%w: %.0f m from the nearest road", routing.ErrNoRoute, w.Distance)
		}
	}
	best := a.Routes[0]
	out := &entity.Route{Distance: best.Distance, Duration: best.Duration, Line: make([]entity.Point, len(best.Geometry.Coordinates))}
	for i, c := range best.Geometry.Coordinates {
		out.Line[i] = entity.Point{Longitude: c[0], Latitude: c[1]}
	}
	for _, l := range best.Legs {
		out.Legs = append(out.Legs, entity.RouteLeg{Distance: l.Distance, Duration: l.Duration})
	}
	return out, nil
}
