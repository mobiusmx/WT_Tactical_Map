package wtclient

import "testing"

func TestClassifyObjectAirfieldMidpoint(t *testing.T) {
	obj := map[string]any{
		"type":  "airfield",
		"icon":  "airfield",
		"color": "#174DFF",
		"sx":    0.10,
		"sy":    0.80,
		"ex":    0.20,
		"ey":    0.70,
	}
	res := classifyObject(obj)
	if res["role"] != "airfield" {
		t.Fatalf("expected role airfield, got %v", res["role"])
	}
	x, okX := toFloat(res["x"])
	y, okY := toFloat(res["y"])
	if !okX || !okY {
		t.Fatalf("expected midpoint x/y to be populated, got x=%v y=%v", res["x"], res["y"])
	}
	if x < 0.149 || x > 0.151 || y < 0.749 || y > 0.751 {
		t.Fatalf("unexpected midpoint: (%v, %v)", x, y)
	}
}

func TestApplyFuelAndTempTelemetry(t *testing.T) {
	tel := emptyTelemetry()
	st := map[string]any{
		"Mfuel, kg":      120.0,
		"Mfuel0, kg":     1000.0,
		"water temp 1, C": 109.5,
		"oil temp 1, C":   95.0,
	}
	applyFuelAndTempTelemetry(tel, nil, st)

	if tel["fuel_low"] != true {
		t.Fatalf("expected fuel_low=true at 12%%, got %v (pct=%v)", tel["fuel_low"], tel["fuel_pct"])
	}
	if tel["fuel_pct"] != 12.0 {
		t.Fatalf("expected fuel_pct=12.0, got %v", tel["fuel_pct"])
	}
	if tel["engine_overheat"] != true {
		t.Fatalf("expected engine_overheat=true at water temp 109.5, got %v", tel["engine_overheat"])
	}

	// Jet engine without water temp: 870 C should trigger overheat
	tel2 := emptyTelemetry()
	st2 := map[string]any{
		"Mfuel, kg":       800.0,
		"Mfuel0, kg":      1000.0,
		"engine temp 1, C": 870.0,
	}
	applyFuelAndTempTelemetry(tel2, nil, st2)
	if tel2["fuel_low"] != false {
		t.Fatalf("expected fuel_low=false at 80%%")
	}
	if tel2["engine_overheat"] != true {
		t.Fatalf("expected engine_overheat=true for jet engine temp 870C")
	}
}
