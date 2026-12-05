package offlinedata

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"math/bits"
	"path/filepath"
	"strings"
	"testing"
)

func projectRoot(t *testing.T) string {
	t.Helper()
	return filepath.Clean(filepath.Join("..", ".."))
}

func TestNewStoreLoadAndGracefulDegrade(t *testing.T) {
	st := NewStore(projectRoot(t))
	stats := st.Stats()

	if !stats.AircraftSpecs.Loaded || stats.AircraftSpecs.Count < 1500 {
		t.Fatalf("expected aircraft_specs loaded >=1500, got %+v", stats.AircraftSpecs)
	}
	if !stats.MissilesIndex.Loaded || stats.MissilesIndex.Count < 150 {
		t.Fatalf("expected missiles_index loaded >=150, got %+v", stats.MissilesIndex)
	}
	if !stats.AircraftMissiles.Loaded || stats.AircraftMissiles.Count < 350 {
		t.Fatalf("expected aircraft_missiles loaded >=350, got %+v", stats.AircraftMissiles)
	}
	if !stats.TerrainIndex.Loaded || stats.TerrainIndex.Count < 150 {
		t.Fatalf("expected terrain_index loaded >=150, got %+v", stats.TerrainIndex)
	}

	// Missing directory must degrade gracefully without panicking
	empty := NewStore(t.TempDir())
	es := empty.Stats()
	if es.AircraftSpecs.Loaded || es.MissilesIndex.Loaded || es.TerrainIndex.Loaded {
		t.Fatalf("expected unloaded stats on empty dir, got %+v", es)
	}
	if _, ok := empty.LookupAircraft("su_27sm"); ok {
		t.Fatalf("expected no lookup hit on empty store")
	}
}

func TestLookupAircraftAndCleanText(t *testing.T) {
	st := NewStore(projectRoot(t))

	spec, ok := st.LookupAircraft("su_27sm")
	if !ok || spec == nil || spec.Category != "fixed_wing" || spec.RefPulloutG <= 0 {
		t.Fatalf("expected su_27sm fixed_wing spec, got ok=%v spec=%+v", ok, spec)
	}

	specHyphen, ok := st.LookupAircraft("A-20G")
	if !ok || specHyphen == nil || specHyphen.ModelKey != "a_20g" {
		t.Fatalf("expected a_20g via hyphen lookup, got ok=%v spec=%+v", ok, specHyphen)
	}
	if bytes.Contains([]byte(specHyphen.NameZh), []byte("\u200b")) {
		t.Fatalf("expected zero-width spaces stripped from NameZh, got %q", specHyphen.NameZh)
	}

	heli, ok := st.LookupAircraft("a_109_eoa2")
	if !ok || heli == nil || heli.Category != "helicopter" {
		t.Fatalf("expected helicopter category for a_109_eoa2, got ok=%v spec=%+v", ok, heli)
	}

	// Short/tank placeholders must not false-match aircraft
	if _, ok := st.LookupAircraft("t80"); ok {
		t.Fatalf("expected short ground key not to match aircraft")
	}
}

func TestComputeLanczosDHashAndMatchTerrain(t *testing.T) {
	// Synthesize a simple left-to-right gradient PNG; right > left -> all bits 1 (0xffffffffffffffff)
	img := image.NewRGBA(image.Rect(0, 0, 128, 128))
	for y := 0; y < 128; y++ {
		for x := 0; x < 128; x++ {
			v := uint8((x * 255) / 127)
			img.Set(x, y, color.RGBA{R: v, G: v, B: v, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	h, ok := ComputeLanczosDHash(buf.Bytes())
	if !ok {
		t.Fatalf("expected dhash computed")
	}
	if dist := bits.OnesCount64(h ^ 0xffffffffffffffff); dist > 2 {
		t.Fatalf("expected near all-ones dhash for horizontal gradient, got %016x (dist=%d)", h, dist)
	}

	st := NewStore(projectRoot(t))
	// Unique coordinate+steps match for moscow (even without image)
	miMoscow := map[string]any{
		"map_min":    []any{-65536.0, -65536.0},
		"map_max":    []any{65536.0, 65536.0},
		"grid_steps": []any{16384.0, 16384.0},
		"grid_zero":  []any{-57344.0, 57344.0},
	}
	tm := st.MatchTerrainMap(miMoscow, nil)
	if tm == nil || tm.LevelID != "moscow" {
		t.Fatalf("expected moscow unique coord match, got %+v", tm)
	}

	// Collision pair (air_afghan vs air_vietnam share identical coords/steps/zero):
	// without image must not guess blindly -> nil
	miAfghan := map[string]any{
		"map_min":    []any{-65536.0, -65536.0},
		"map_max":    []any{65536.0, 65536.0},
		"grid_steps": []any{9216.0, 9216.0},
		"grid_zero":  []any{-59904.0, 59904.0},
	}
	if tmNoImg := st.MatchTerrainMap(miAfghan, nil); tmNoImg != nil {
		t.Fatalf("expected nil when air_afghan/air_vietnam collide without image, got %+v", tmNoImg)
	}
}

func TestEnsureTerrainLoadedAndQueryElevation(t *testing.T) {
	st := NewStore(projectRoot(t))
	if !st.EnsureTerrainLoaded("air_afghan") {
		t.Fatalf("failed to load air_afghan.hmap.gz")
	}
	if !st.HasActiveTerrain() || st.ActiveTerrainLevelID() != "air_afghan" {
		t.Fatalf("expected active terrain air_afghan")
	}

	elev, ok := st.QueryElevation(0, 0)
	if !ok || elev < 1400.0 || elev > 5400.0 {
		t.Fatalf("unexpected elevation at air_afghan (0,0): ok=%v elev=%v", ok, elev)
	}
	// Verify NormalizedToWorld orientation (ny=0 -> north=map_max[1])
	wx, wz, okN := NormalizedToWorld(0.5, 0.0, map[string]any{
		"map_min": []any{-65536.0, -65536.0},
		"map_max": []any{65536.0, 65536.0},
	})
	if !okN || math.Abs(wx) > 1e-6 || math.Abs(wz-65536.0) > 1e-6 {
		t.Fatalf("unexpected NormalizedToWorld result: (%v, %v, %v)", wx, wz, okN)
	}

	st.UnloadTerrain()
	if st.HasActiveTerrain() {
		t.Fatalf("expected terrain unloaded")
	}
}

func TestTerrainOrientationAndRealHmapSamples(t *testing.T) {
	st := NewStore(projectRoot(t))

	type sampleCase struct {
		levelID string
		minH    float64
		maxH    float64
		minX    float64
		maxX    float64
		minZ    float64
		maxZ    float64
		nw      float64
		ne      float64
		sw      float64
		se      float64
		center  float64
	}

	cases := []sampleCase{
		{
			levelID: "air_afghan",
			minH:    1448.755, maxH: 5325.398,
			minX: -65536, maxX: 65536, minZ: -65536, maxZ: 65536,
			nw: 2568.773, ne: 4355.927, sw: 2926.121, se: 2042.245, center: 2295.201,
		},
		{
			levelID: "avg_rheinland",
			minH:    9.139, maxH: 41.437,
			minX: 0, maxX: 4096, minZ: 0, maxZ: 4096,
			nw: 18.615, ne: 18.969, sw: 24.609, se: 21.862, center: 30.435,
		},
		{
			levelID: "spain",
			minH:    -217.733, maxH: 1333.501,
			minX: -65536, maxX: 65536, minZ: -65536, maxZ: 65536,
			nw: 783.616, ne: 917.590, sw: 1273.615, se: -199.436, center: 707.066,
		},
	}

	for _, tc := range cases {
		if !st.EnsureTerrainLoaded(tc.levelID) {
			t.Fatalf("failed to load %s", tc.levelID)
		}
		pts := []struct {
			label string
			wx    float64
			wz    float64
			want  float64
		}{
			{"NW", tc.minX, tc.maxZ, tc.nw},
			{"NE", tc.maxX, tc.maxZ, tc.ne},
			{"SW", tc.minX, tc.minZ, tc.sw},
			{"SE", tc.maxX, tc.minZ, tc.se},
			{"Center", 0.5 * (tc.minX + tc.maxX), 0.5 * (tc.minZ + tc.maxZ), tc.center},
		}
		for _, pt := range pts {
			gotRaw, okRaw := st.QueryRawElevation(pt.wx, pt.wz)
			if !okRaw {
				t.Fatalf("%s %s QueryRawElevation failed", tc.levelID, pt.label)
			}
			if math.Abs(gotRaw-pt.want) > 0.1 {
				t.Fatalf("%s %s raw mismatch: got %.3f, want %.3f", tc.levelID, pt.label, gotRaw, pt.want)
			}
			got, ok := st.QueryElevation(pt.wx, pt.wz)
			if !ok {
				t.Fatalf("%s %s QueryElevation failed", tc.levelID, pt.label)
			}
			if tc.levelID == "spain" && pt.label == "SE" {
				if got < 1.0-0.01 {
					t.Fatalf("expected spain SE submerged seabed clamped to water_level 1.0m, got %.3f", got)
				}
			} else if math.Abs(got-pt.want) > 0.1 {
				t.Fatalf("%s %s mismatch: got %.3f, want %.3f", tc.levelID, pt.label, got, pt.want)
			}
		}

		// Verify out-of-bounds clamping stays within valid terrain range
		for _, oob := range [][2]float64{
			{tc.minX - 5000, tc.maxZ + 5000},
			{tc.maxX + 5000, tc.minZ - 5000},
		} {
			got, ok := st.QueryRawElevation(oob[0], oob[1])
			if !ok || got < tc.minH-0.5 || got > tc.maxH+0.5 {
				t.Fatalf("%s OOB (%.0f, %.0f) invalid: ok=%v got=%.3f range=[%.3f, %.3f]",
					tc.levelID, oob[0], oob[1], ok, got, tc.minH, tc.maxH)
			}
		}
	}

	// Verify WorldToNormalized <-> NormalizedToWorld roundtrip
	mi := map[string]any{
		"map_min": []any{-65536.0, -65536.0},
		"map_max": []any{65536.0, 65536.0},
	}
	for _, p := range [][2]float64{{0.15, 0.25}, {0.5, 0.5}, {0.88, 0.72}} {
		wx, wz, ok1 := NormalizedToWorld(p[0], p[1], mi)
		nx, ny, ok2 := WorldToNormalized(wx, wz, mi)
		if !ok1 || !ok2 || math.Abs(nx-p[0]) > 1e-6 || math.Abs(ny-p[1]) > 1e-6 {
			t.Fatalf("roundtrip failed for %v -> (%v,%v) -> (%v,%v)", p, wx, wz, nx, ny)
		}
	}
	st.UnloadTerrain()
}

func TestInterpolateEnvelope24Sectors(t *testing.T) {
	st := NewStore(projectRoot(t))
	acM, ok := st.LookupAircraftMissiles("su_27sm")
	if !ok || len(acM.Missiles) == 0 {
		t.Fatalf("expected missiles for su_27sm")
	}
	defID := st.PickDefaultMissileID(acM)
	if defID == "" {
		t.Fatalf("expected non-empty default missile")
	}

	env, ok := st.InterpolateEnvelope("us_aim_120a", 4500.0, 1.0, "own")
	if !ok || env == nil {
		t.Fatalf("expected interpolated envelope for us_aim_120a")
	}
	if len(env.Sectors) != 24 {
		t.Fatalf("expected 24 sectors, got %d", len(env.Sectors))
	}
	var rHead, rTail float64
	for _, s := range env.Sectors {
		if s.AngleDeg == 0 {
			rHead = s.RMaxM
		}
		if s.AngleDeg == 180 {
			rTail = s.RMaxM
		}
	}
	if rHead <= rTail {
		t.Fatalf("expected head-on r_max (%v) > tail-chase r_max (%v)", rHead, rTail)
	}
	if env.HeadOnRNezM <= 0 || env.HeadOnRNezM >= env.HeadOnRMaxM {
		t.Fatalf("expected 0 < HeadOnRNezM < HeadOnRMaxM, got nez=%d max=%d", env.HeadOnRNezM, env.HeadOnRMaxM)
	}
}

func TestLoadBombsAndAircraftBombsLookup(t *testing.T) {
	st := NewStore(projectRoot(t))
	stats := st.Stats()

	if !stats.BombsPhysics.Loaded || stats.BombsPhysics.Count < 400 {
		t.Fatalf("expected bombs_physics loaded >=400, got %+v", stats.BombsPhysics)
	}
	if !stats.AircraftBombs.Loaded || stats.AircraftBombs.Count < 1000 {
		t.Fatalf("expected aircraft_bombs loaded >=1000, got %+v", stats.AircraftBombs)
	}

	mk82, ok := st.GetBombSpec("us_500lb_mk_82_ldgp")
	if !ok || mk82.Category != "conventional" || mk82.MassKg <= 200 {
		t.Fatalf("expected us_500lb_mk_82_ldgp conventional spec, got ok=%v spec=%+v", ok, mk82)
	}
	snakeye, ok := st.GetBombSpec("us_500lb_mk_82_ldgp_snakeye")
	if !ok || snakeye.Category != "retarded" || snakeye.BrakeCxK == nil || *snakeye.BrakeCxK < 100 {
		t.Fatalf("expected retarded snakeye spec with brake_cx_k, got ok=%v spec=%+v", ok, snakeye)
	}

	retarded := st.SearchBombs("", "retarded", 0)
	if len(retarded) < 40 {
		t.Fatalf("expected >=40 retarded bombs, got %d", len(retarded))
	}
	snkHits := st.SearchBombs("snakeye", "", 10)
	if len(snkHits) < 2 {
		t.Fatalf("expected >=2 snakeye hits, got %d", len(snkHits))
	}

	opts, defID := st.ResolveBombOptionsForAircraft("A-20G")
	if len(opts) == 0 || defID == "" {
		t.Fatalf("expected bomb options and default id for A-20G, got len=%d def=%q", len(opts), defID)
	}
}

func TestSearchAircraftAndMissileDetails(t *testing.T) {
	st := NewStore(filepath.Clean(filepath.Join("..", "..")))
	hits := st.SearchAircraft("f_16c", true, 20)
	if len(hits) == 0 {
		t.Fatalf("expected SearchAircraft('f_16c') to return at least 1 hit")
	}
	spec, missiles := st.GetAircraftMissileDetails("f_16c")
	if spec == nil || len(missiles) == 0 {
		t.Fatalf("expected F-16C spec and legal missiles, got spec=%v len=%d", spec, len(missiles))
	}

	// Symbol-stripped fuzzy & prefix-ranked search tests (3D-4 Item 9)
	hasKey := func(items []AircraftSearchItem, wantSub string) bool {
		for _, it := range items {
			if strings.Contains(it.ModelKey, wantSub) {
				return true
			}
		}
		return false
	}

	if hitsF := st.SearchAircraft("F", true, 25); len(hitsF) == 0 || (!hasKey(hitsF, "f_16") && !hasKey(hitsF, "f_15") && !hasKey(hitsF, "f_18") && !hasKey(hitsF, "fa_18")) {
		t.Fatalf("expected SearchAircraft('F') to surface F-series jets in top 25, got %+v", hitsF[:min(5, len(hitsF))])
	}
	if hitsF18 := st.SearchAircraft("F18", true, 20); !hasKey(hitsF18, "fa_18c_late") {
		t.Fatalf("expected SearchAircraft('F18') to match fa_18c_late, got %+v", hitsF18)
	}
	if hitsF4S := st.SearchAircraft("F4S", true, 20); !hasKey(hitsF4S, "f_4s") {
		t.Fatalf("expected SearchAircraft('F4S') to match f_4s, got %+v", hitsF4S)
	}
	if hitsJ10 := st.SearchAircraft("J10", true, 20); !hasKey(hitsJ10, "j_10a") {
		t.Fatalf("expected SearchAircraft('J10') to match j_10a, got %+v", hitsJ10)
	}
	if hitsZhJ := st.SearchAircraft("歼", true, 20); !hasKey(hitsZhJ, "j_10a") && !hasKey(hitsZhJ, "j_7") {
		t.Fatalf("expected SearchAircraft('歼') to match Chinese J-series, got %+v", hitsZhJ)
	}
	if hitsZhSu := st.SearchAircraft("苏", true, 20); !hasKey(hitsZhSu, "su_27") {
		t.Fatalf("expected SearchAircraft('苏') to match Su-series, got %+v", hitsZhSu)
	}
}

func TestTerrainWaterLevelClampEliminatesNegativeSeabed(t *testing.T) {
	st := NewStore(projectRoot(t))
	if !st.EnsureTerrainLoaded("air_denmark") {
		t.Fatalf("failed to load air_denmark")
	}
	defer st.UnloadTerrain()

	// air_denmark center is submerged Baltic seabed (~ -89.5m) with water_level_m = 0.0
	raw, okRaw := st.QueryRawElevation(0, 0)
	clamped, ok := st.QueryElevation(0, 0)
	if !okRaw || !ok {
		t.Fatalf("expected valid elevation query at (0,0)")
	}
	if raw >= -10.0 {
		t.Fatalf("expected raw air_denmark seabed < -10m, got %.2f", raw)
	}
	if clamped < 0.0 {
		t.Fatalf("expected clamped surface elevation >= 0.0m, got %.2f", clamped)
	}
}
