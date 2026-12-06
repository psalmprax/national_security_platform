package db

import "testing"

func TestETAFollowsTheCountrysRoads(t *testing.T) {
	t.Setenv("NSP_ROAD_SPEED_KMH", "")
	t.Setenv("NSP_ROAD_DETOUR_FACTOR", "")
	if got := EstimateETAMinutes(10000, "PATROL_VEHICLE"); got != 21 { // 13.5 km at 40 km/h
		t.Fatalf("default ETA %d", got)
	}
	t.Setenv("NSP_ROAD_SPEED_KMH", "60")
	t.Setenv("NSP_ROAD_DETOUR_FACTOR", "1.2")
	if got := EstimateETAMinutes(10000, "PATROL_VEHICLE"); got != 12 { // 12 km at 60 km/h
		t.Fatalf("configured ETA %d", got)
	}
	t.Setenv("NSP_ROAD_SPEED_KMH", "nonsense")
	if got := EstimateETAMinutes(10000, "HELICOPTER"); got != 4 { // flies direct at 180 km/h
		t.Fatalf("helicopter ETA %d", got)
	}
}
