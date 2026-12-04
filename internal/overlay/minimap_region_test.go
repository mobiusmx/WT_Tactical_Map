package overlay

import "testing"

func TestComputePhysicalMinimapRect(t *testing.T) {
	r, dpr, ok := ComputePhysicalMinimapRect(1920, 0, MinimapClientRect{
		Visible: true,
		Left:    20,
		Top:     40,
		Width:   320,
		Height:  320,
		DPR:     1.5,
	})
	if !ok || dpr != 1.5 {
		t.Fatalf("expected ok=true dpr=1.5, got ok=%v dpr=%v", ok, dpr)
	}
	if r.Left != 1950 || r.Top != 60 || r.Right != 2430 || r.Bottom != 540 {
		t.Fatalf("unexpected physical rect: %+v", r)
	}

	if _, _, okHidden := ComputePhysicalMinimapRect(0, 0, MinimapClientRect{Visible: false, Width: 320, Height: 320}); okHidden {
		t.Fatalf("expected hidden rect to return ok=false")
	}
}

func TestEvaluateMinimapHoverMode_TwoStateBoundaries(t *testing.T) {
	base := MinimapHoverEvalInput{
		Running:        true,
		Visible:        true,
		Interactive:    false,
		MinimapEnabled: true,
		CursorVisible:  true,
		CursorX:        250,
		CursorY:        250,
		MinimapRect:    ScreenRect{Left: 100, Top: 100, Right: 500, Bottom: 500},
		HasMinimapRect: true,
	}

	// 1. Frame locked + visible cursor inside minimap (NO keyboard key needed) -> true
	if !EvaluateMinimapHoverMode(base) {
		t.Fatalf("expected true when visible cursor is inside minimap")
	}

	// 2. Visible cursor outside minimap (transparent background / top compass / spawn buttons) -> false
	outside := base
	outside.CursorX = 40
	outside.CursorY = 40
	if EvaluateMinimapHoverMode(outside) {
		t.Fatalf("expected false when cursor is outside minimap")
	}

	// 3. Game combat aim lock (cursor hidden) even over minimap -> false (strictly click-through)
	hiddenCursor := base
	hiddenCursor.CursorVisible = false
	if EvaluateMinimapHoverMode(hiddenCursor) {
		t.Fatalf("expected false when cursor is hidden by game")
	}

	// 4. Active drag moves briefly outside while button held + cursor visible -> true
	draggingOut := outside
	draggingOut.PrevHoverActive = true
	draggingOut.MouseButtonDown = true
	if !EvaluateMinimapHoverMode(draggingOut) {
		t.Fatalf("expected true while continuing active drag with mouse button held")
	}

	// 5. Releasing mouse button outside minimap immediately restores click-through -> false
	releaseBtn := draggingOut
	releaseBtn.MouseButtonDown = false
	if EvaluateMinimapHoverMode(releaseBtn) {
		t.Fatalf("expected false once mouse button is released outside minimap")
	}

	// 6. Frame Unlocked (Interactive == true) -> false (edit mode handles whole frame separately)
	editMode := base
	editMode.Interactive = true
	if EvaluateMinimapHoverMode(editMode) {
		t.Fatalf("expected false in Frame Unlocked mode (Interactive=true)")
	}

	// 7. Hidden / disabled / hotkey capture / missing rect -> false
	for _, mod := range []func(*MinimapHoverEvalInput){
		func(i *MinimapHoverEvalInput) { i.Visible = false },
		func(i *MinimapHoverEvalInput) { i.MinimapEnabled = false },
		func(i *MinimapHoverEvalInput) { i.HotkeyCaptureActive = true },
		func(i *MinimapHoverEvalInput) { i.HasMinimapRect = false },
	} {
		in := base
		mod(&in)
		if EvaluateMinimapHoverMode(in) {
			t.Fatalf("expected false for disabled/hidden/capture state: %+v", in)
		}
	}
}
