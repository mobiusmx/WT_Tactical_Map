package wtclient

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"wt-tactical-map/internal/store"
)

func makeTestPNG(w, h int, c color.NRGBA) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func TestComputeMapViewSignature_ChangesOnBoundsOrGridSteps(t *testing.T) {
	airMI := map[string]any{
		"valid":          true,
		"map_generation": 12,
		"map_min":        []float64{-16384, -16384},
		"map_max":        []float64{16384, 16384},
		"grid_steps":     []float64{4096, 4096},
		"grid_size":      []float64{32768, 32768},
	}
	groundMI := map[string]any{
		"valid":          true,
		"map_generation": 12, // same generation!
		"map_min":        []float64{-1024, -1024},
		"map_max":        []float64{1024, 1024},
		"grid_steps":     []float64{256, 256},
		"grid_size":      []float64{2048, 2048},
	}
	sAir := ComputeMapViewSignature(airMI)
	sGround := ComputeMapViewSignature(groundMI)
	if sAir == "" || sGround == "" || sAir == sGround {
		t.Fatalf("expected different MapViewSignature for air vs ground, got air=%q ground=%q", sAir, sGround)
	}
	if !IsGroundScale(groundMI) || IsGroundScale(airMI) {
		t.Fatalf("expected IsGroundScale(ground)=true and IsGroundScale(air)=false")
	}
}

func TestComputeNormalizedCrop_ExactBoundsAlignment(t *testing.T) {
	air := MapBounds{MinX: -16384, MinY: -16384, MaxX: 16384, MaxY: 16384}
	ground := MapBounds{MinX: -1024, MinY: -1024, MaxX: 1024, MaxY: 1024}
	crop, ok := ComputeNormalizedCrop(air, ground)
	if !ok {
		t.Fatalf("expected valid normalized crop")
	}
	// Centered 2048/32768 = 0.0625 -> [0.46875, 0.46875, 0.53125, 0.53125]
	if math.Abs(crop[0]-0.4688) > 0.001 || math.Abs(crop[1]-0.4688) > 0.001 ||
		math.Abs(crop[2]-0.5313) > 0.001 || math.Abs(crop[3]-0.5313) > 0.001 {
		t.Fatalf("unexpected crop: %+v", crop)
	}
}

func TestClient_AirToGroundFallbackCropAndGenuineTextureReset(t *testing.T) {
	airPNG := makeTestPNG(64, 64, color.NRGBA{R: 30, G: 60, B: 90, A: 255})
	groundPNG := makeTestPNG(64, 64, color.NRGBA{R: 120, G: 90, B: 40, A: 255})

	var phase atomic.Int32 // 0=air, 1=ground same bytes, 2=ground new bytes
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/map_info.json":
			w.Header().Set("Content-Type", "application/json")
			if phase.Load() == 0 {
				_, _ = w.Write([]byte(`{"valid":true,"map_generation":77,"map_min":[-16384,-16384],"map_max":[16384,16384],"grid_steps":[4096,4096],"grid_size":[32768,32768],"hud_type":1}`))
			} else {
				_, _ = w.Write([]byte(`{"valid":true,"map_generation":77,"map_min":[-1024,-1024],"map_max":[1024,1024],"grid_steps":[256,256],"grid_size":[2048,2048],"hud_type":0}`))
			}
		case "/map_obj.json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"type":"capture_zone","icon":"capture_zone","x":0.5,"y":0.5},{"type":"ground_model","icon":"Player","x":0.2,"y":0.8}]`))
		case "/indicators":
			w.Header().Set("Content-Type", "application/json")
			if phase.Load() == 0 {
				_, _ = w.Write([]byte(`{"valid":true,"army":"air","type":"f_16c","speed":200}`))
			} else {
				_, _ = w.Write([]byte(`{"valid":true,"army":"tank","type":"us_m1_abrams","speed":10}`))
			}
		case "/state":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"valid":true}`))
		case "/hudmsg":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"events":[],"damage":[{"id":1,"msg":"Start"}]}`))
		case "/map.img", "/map_img.jpg":
			w.Header().Set("Content-Type", "image/png")
			if phase.Load() <= 1 {
				_, _ = w.Write(airPNG)
			} else {
				_, _ = w.Write(groundPNG)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	rs, err := store.NewRouteStore(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg := DefaultAppConfig()
	cfg.WTHost = srv.URL
	c := NewClient(cfg, rs, false)

	// 1. Air viewport
	phase.Store(0)
	if !c.pollOnce() {
		t.Fatalf("expected pollOnce active in phase 0")
	}
	st0 := c.GetState()
	lc0 := st0["lifecycle"].(map[string]any)
	matchID0 := lc0["match_id"].(string)
	ver0 := int(st0["map_img_version"].(float64))
	crop0 := st0["map_img_crop"].([]any)
	if crop0[0].(float64) != 0 || crop0[2].(float64) != 1 {
		t.Fatalf("expected full crop in phase 0, got %+v", crop0)
	}

	// 2. Ground viewport, WT returns SAME airPNG bytes -> fallback crop computed, version incremented, MatchID preserved
	phase.Store(1)
	c.nextMapInfoAt = c.nextMapInfoAt.Add(-10 * 1e9)
	if !c.pollOnce() {
		t.Fatalf("expected pollOnce active in phase 1")
	}
	st1 := c.GetState()
	lc1 := st1["lifecycle"].(map[string]any)
	if lc1["match_id"].(string) != matchID0 {
		t.Fatalf("MatchID must stay locked across viewport switch: %s != %s", lc1["match_id"], matchID0)
	}
	ver1 := int(st1["map_img_version"].(float64))
	if ver1 <= ver0 {
		t.Fatalf("expected map_img_version to increment on viewport switch: ver0=%d ver1=%d", ver0, ver1)
	}
	crop1 := st1["map_img_crop"].([]any)
	if crop1[0].(float64) <= 0.4 || crop1[2].(float64) >= 0.6 {
		t.Fatalf("expected cropped ground sub-region when bytes unchanged, got %+v", crop1)
	}

	// 3. Same ground viewport, WT now returns genuine groundPNG bytes -> crop resets to [0,0,1,1]
	// Trigger via a slight grid_steps change or direct load + evaluateViewportCrop verification
	phase.Store(2)
	c.nextMapInfoAt = c.nextMapInfoAt.Add(-10 * 1e9)
	c.cachedImgBytes = nil // simulate next image fetch returning new texture
	if !c.pollOnce() {
		t.Fatalf("expected pollOnce active in phase 2")
	}
	st2 := c.GetState()
	crop2 := st2["map_img_crop"].([]any)
	if crop2[0].(float64) != 0 || crop2[2].(float64) != 1 {
		t.Fatalf("expected full crop [0,0,1,1] once genuine ground texture arrives, got %+v", crop2)
	}
}
