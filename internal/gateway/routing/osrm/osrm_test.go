package osrm

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/ports/routing"
)

func TestRoute(t *testing.T) {
	status, reply, path := 200, `{"code":"Ok","routes":[{"distance":1500.5,"duration":240,"geometry":{"coordinates":[[107.6,-6.9],[107.61,-6.91]]},
		"legs":[{"distance":1500.5,"duration":240}]}]}`, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.String()
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	}))
	defer srv.Close()
	r := New(srv.URL + "/")
	points := []entity.Point{{Latitude: -6.9, Longitude: 107.6}, {Latitude: -6.91, Longitude: 107.61}}

	got, err := r.Route(context.Background(), points)
	if err != nil {
		t.Fatal(err)
	}
	// Longitude first, on the way out and back.
	if want := "/route/v1/driving/107.600000,-6.900000;107.610000,-6.910000?overview=full&geometries=geojson&steps=false"; path != want {
		t.Fatalf("path = %s", path)
	}
	if got.Distance != 1500.5 || got.Line[1] != points[1] || len(got.Legs) != 1 || got.Legs[0].Duration != 240 {
		t.Fatalf("route = %+v", got)
	}

	for _, c := range []struct {
		status int
		reply  string
		final  bool
	}{
		{400, `{"code":"NoRoute","message":"x"}`, true},
		{400, `{"code":"NoSegment"}`, true},
		{200, `{"code":"Ok","waypoints":[{"distance":102011},{"distance":3}],"routes":[{"legs":[{"distance":1}]}]}`, true},
		{400, `{"code":"InvalidQuery"}`, false},
		{200, `{"code":"Ok","routes":[]}`, false},
		{502, `<html>`, false},
	} {
		status, reply = c.status, c.reply
		if _, err := r.Route(context.Background(), points); err == nil || errors.Is(err, routing.ErrNoRoute) != c.final {
			t.Errorf("%s: %v", c.reply, err)
		}
	}
}
