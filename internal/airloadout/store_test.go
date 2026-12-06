package airloadout

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"wt-tactical-map/internal/aihub"
)

func TestStoreThreeTierResolutionAndPersistence(t *testing.T) {
	dir := t.TempDir()
	st := NewStore(dir)

	// 1. Built-in preset match (Tier 2)
	res1 := st.Resolve("aircraft/f-16c", 900, 950, 0.9, "")
	if res1.Source != "builtin" || res1.ModelKey != "f_16c" || res1.ActivePreset.OuterRadiusM != 32000 {
		t.Fatalf("expected builtin f_16c, got %+v", res1)
	}

	// 2. User custom override (Tier 1 > Tier 2)
	_, err := st.UpsertUserPreset(UpsertPresetInput{
		ModelKey:     "f-16c",
		DisplayName:  "F-16C 自定义",
		PresetID:     "custom_ir",
		PresetName:   "纯格斗",
		InnerRadiusM: 3500,
		OuterRadiusM: 6000,
	})
	if err != nil {
		t.Fatalf("UpsertUserPreset failed: %v", err)
	}
	res2 := st.Resolve("f_16c", 900, 950, 0.9, "custom_ir")
	if res2.Source != "user" || res2.ActivePreset.OuterRadiusM != 6000 {
		t.Fatalf("expected user override 6000m, got %+v", res2)
	}

	// Verify persisted on disk under user_extensions/air_loadouts.json
	if _, err := os.Stat(filepath.Join(dir, "user_extensions", "air_loadouts.json")); err != nil {
		t.Fatalf("expected user_extensions/air_loadouts.json to exist: %v", err)
	}
	stReload := NewStore(dir)
	if r := stReload.Resolve("f_16c", 900, 950, 0.9, ""); r.Source != "user" {
		t.Fatalf("expected reloaded user library hit, got %+v", r)
	}

	// Delete custom override => falls back to builtin
	if err := stReload.DeleteUserPreset("f_16c", "custom_ir"); err != nil {
		t.Fatalf("DeleteUserPreset failed: %v", err)
	}
	res3 := stReload.Resolve("f_16c", 900, 950, 0.9, "")
	if res3.Source != "builtin" {
		t.Fatalf("expected fallback to builtin after delete, got %+v", res3)
	}

	// 3. Tier 3 fallback by speed/era for unknown plane
	resProp := stReload.Resolve("bf_109_g2", 420, 440, 0.36, "")
	if resProp.Source != "fallback" || resProp.ActivePreset.OuterRadiusM != 2500 {
		t.Fatalf("expected prop fallback 2500m, got %+v", resProp)
	}
	resJet := stReload.Resolve("mystery_supersonic_x", 1050, 1200, 1.05, "")
	if resJet.Source != "fallback" || resJet.ActivePreset.OuterRadiusM != 22000 {
		t.Fatalf("expected modern supersonic fallback 22000m, got %+v", resJet)
	}
}

func TestStoreExportAndImport(t *testing.T) {
	dir := t.TempDir()
	st := NewStore(dir)
	_, err := st.UpsertUserPreset(UpsertPresetInput{
		ModelKey:     "j_10a",
		PresetName:   "PL-12 满载",
		InnerRadiusM: 4200,
		OuterRadiusM: 34000,
	})
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	exported, err := st.ExportUserJSON()
	if err != nil {
		t.Fatalf("export: %v", err)
	}

	dir2 := t.TempDir()
	st2 := NewStore(dir2)
	cnt, err := st2.ImportUserJSON(exported, true)
	if err != nil || cnt != 1 {
		t.Fatalf("import failed: cnt=%d err=%v", cnt, err)
	}
	res := st2.Resolve("j_10a", 900, 950, 0.9, "")
	if res.Source != "user" || res.ActivePreset.OuterRadiusM != 34000 {
		t.Fatalf("expected imported j_10a 34000m, got %+v", res)
	}
}

func TestExtractFromScreenshot(t *testing.T) {
	hubEmpty := aihub.NewHub(t.TempDir())
	_, err := ExtractFromScreenshot(context.Background(), hubEmpty, "data:image/png;base64,AAA", "f_16c")
	if !errors.Is(err, ErrVisionNotConfigured) {
		t.Fatalf("expected ErrVisionNotConfigured, got %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		resp := map[string]any{
			"choices": []map[string]any{
				{
					"message": map[string]any{
						"content": `{"model_key":"su_27sm","display_name":"Su-27SM","preset_name":"R-77+R-73","inner_label":"R-73 NEZ","outer_label":"R-77","inner_radius_m":4100,"outer_radius_m":29000,"confidence":"high","note":"ok"}`,
					},
				},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	hub := aihub.NewHub(t.TempDir())
	_, err = hub.SaveConfig(aihub.SaveHubInput{
		Vision: aihub.SlotUpdateInput{
			Enabled:  true,
			Provider: "custom",
			BaseURL:  srv.URL + "/v1",
			APIKey:   "sk-vision-test-1234",
			Model:    "vision-test",
		},
	})
	if err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	out, err := ExtractFromScreenshot(context.Background(), hub, "data:image/png;base64,iVBORw0KGgo=", "")
	if err != nil {
		t.Fatalf("ExtractFromScreenshot failed: %v", err)
	}
	if out.ModelKey != "su_27sm" || out.InnerRadiusM != 4100 || out.OuterRadiusM != 29000 {
		t.Fatalf("unexpected extract output: %+v", out)
	}
}

func TestPresetBombFieldsAndLegacyCompatibility(t *testing.T) {
	dir := t.TempDir()
	extDir := filepath.Join(dir, "user_extensions")
	if err := os.MkdirAll(extDir, 0o755); err != nil {
		t.Fatalf("mkdir user_extensions: %v", err)
	}
	// Legacy air_loadouts.json without bomb_ids / default_bomb_id
	legacy := `{
  "version": 1,
  "aircraft": {
    "f_16c": {
      "model_key": "f_16c",
      "display_name": "F-16C",
      "presets": [
        {
          "id": "legacy_1",
          "name": "Legacy A2A",
          "inner_radius_m": 4000,
          "outer_radius_m": 25000,
          "missile_ids": ["us_aim_120a"]
        }
      ]
    }
  }
}`
	if err := os.WriteFile(filepath.Join(extDir, "air_loadouts.json"), []byte(legacy), 0o644); err != nil {
		t.Fatalf("write legacy json: %v", err)
	}

	st := NewStore(dir)
	leg, ok := st.FindPreset("f_16c", "legacy_1")
	if !ok || leg.Name != "Legacy A2A" || len(leg.BombIDs) != 0 || leg.DefaultBombID != "" {
		t.Fatalf("unexpected legacy preset load: ok=%v preset=%+v", ok, leg)
	}

	// Save bomb + missile preset
	_, err := st.UpsertUserPreset(UpsertPresetInput{
		ModelKey:      "fa_18c_late",
		DisplayName:   "F/A-18C Late",
		PresetID:      "cas_1",
		PresetName:    "AIM-9M + Mk84/Mk82",
		MissileIDs:    []string{"us_aim9m_sidewinder"},
		BombIDs:       []string{"us_500lb_mk_82_ldgp", "us_2000lb_mk_84_ldgp", "us_500lb_mk_82_ldgp"},
		DefaultBombID: "us_2000lb_mk_84_ldgp",
	})
	if err != nil {
		t.Fatalf("UpsertUserPreset failed: %v", err)
	}

	// Save bomb-only preset without explicit inner/outer radius
	_, err = st.UpsertUserPreset(UpsertPresetInput{
		ModelKey:      "a_10a_early",
		PresetID:      "iron_only",
		PresetName:    "Mk82 Snakeye",
		BombIDs:       []string{"us_500lb_mk_82_ldgp_snakeye"},
		DefaultBombID: "us_500lb_mk_82_ldgp_snakeye",
	})
	if err != nil {
		t.Fatalf("UpsertUserPreset bomb-only failed: %v", err)
	}

	st2 := NewStore(dir)
	cas, ok := st2.FindPreset("fa_18c_late", "cas_1")
	if !ok || cas.DefaultBombID != "us_2000lb_mk_84_ldgp" || len(cas.BombIDs) != 2 {
		t.Fatalf("expected persisted bomb_ids & default_bomb_id, got ok=%v preset=%+v", ok, cas)
	}
	ironOnly, ok := st2.FindPreset("a_10a_early", "iron_only")
	if !ok || ironOnly.DefaultBombID != "us_500lb_mk_82_ldgp_snakeye" || ironOnly.InnerRadiusM != 3500 {
		t.Fatalf("expected bomb-only preset defaults, got ok=%v preset=%+v", ok, ironOnly)
	}
}

func TestResolve_PlaceholderDisplayNamesSanitized(t *testing.T) {
	st := NewStore(t.TempDir())
	envDummy := st.Resolve("dummy_plane", 180, 190, 0.16, "")
	if envDummy.DisplayName == "..." || envDummy.DisplayName == "dummy_plane" || envDummy.DisplayName == "" {
		t.Fatalf("expected human-readable fallback name for dummy_plane, got %q", envDummy.DisplayName)
	}
	envDots := st.Resolve("...", 180, 190, 0.16, "")
	if envDots.DisplayName == "..." || envDots.DisplayName == "" {
		t.Fatalf("expected sanitized fallback name for '...', got %q", envDots.DisplayName)
	}
}
