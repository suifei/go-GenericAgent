package uidetect

import (
	"testing"
)

// ── max32 / min32 ─────────────────────────────────────────────────────────────

func TestMax32_LargerFirst(t *testing.T) {
	if max32(3.0, 1.0) != 3.0 {
		t.Error("max32(3,1) should be 3")
	}
}

func TestMax32_LargerSecond(t *testing.T) {
	if max32(1.0, 3.0) != 3.0 {
		t.Error("max32(1,3) should be 3")
	}
}

func TestMax32_Equal(t *testing.T) {
	if max32(2.0, 2.0) != 2.0 {
		t.Error("max32(2,2) should be 2")
	}
}

func TestMin32_SmallerFirst(t *testing.T) {
	if min32(1.0, 3.0) != 1.0 {
		t.Error("min32(1,3) should be 1")
	}
}

func TestMin32_SmallerSecond(t *testing.T) {
	if min32(3.0, 1.0) != 1.0 {
		t.Error("min32(3,1) should be 1")
	}
}

func TestMin32_Equal(t *testing.T) {
	if min32(5.0, 5.0) != 5.0 {
		t.Error("min32(5,5) should be 5")
	}
}

// ── clamp ─────────────────────────────────────────────────────────────────────

func TestClamp_WithinRange(t *testing.T) {
	if clamp(5, 0, 10) != 5 {
		t.Error("clamp(5,0,10) should be 5")
	}
}

func TestClamp_BelowLow(t *testing.T) {
	if clamp(-1, 0, 10) != 0 {
		t.Error("clamp(-1,0,10) should be 0")
	}
}

func TestClamp_AboveHigh(t *testing.T) {
	if clamp(15, 0, 10) != 10 {
		t.Error("clamp(15,0,10) should be 10")
	}
}

func TestClamp_EqualToLow(t *testing.T) {
	if clamp(0, 0, 10) != 0 {
		t.Error("clamp(0,0,10) should be 0")
	}
}

func TestClamp_EqualToHigh(t *testing.T) {
	if clamp(10, 0, 10) != 10 {
		t.Error("clamp(10,0,10) should be 10")
	}
}

// ── iou ───────────────────────────────────────────────────────────────────────

func TestIoU_NoOverlap(t *testing.T) {
	a := [4]float32{0, 0, 10, 10}
	b := [4]float32{20, 20, 30, 30}
	if iou(a, b) != 0 {
		t.Errorf("iou of non-overlapping boxes should be 0, got %f", iou(a, b))
	}
}

func TestIoU_FullOverlap(t *testing.T) {
	a := [4]float32{0, 0, 10, 10}
	result := iou(a, a)
	if result != 1.0 {
		t.Errorf("iou of identical boxes should be 1.0, got %f", result)
	}
}

func TestIoU_PartialOverlap(t *testing.T) {
	a := [4]float32{0, 0, 10, 10}
	b := [4]float32{5, 5, 15, 15}
	result := iou(a, b)
	// intersection = 5x5=25, union = 100+100-25=175, iou = 25/175 ≈ 0.1429
	if result <= 0 || result >= 1 {
		t.Errorf("iou of partial-overlap boxes should be in (0,1), got %f", result)
	}
}

func TestIoU_TouchingEdges_ZeroArea(t *testing.T) {
	// Boxes touch at a line — intersection area is zero
	a := [4]float32{0, 0, 10, 10}
	b := [4]float32{10, 0, 20, 10}
	if iou(a, b) != 0 {
		t.Errorf("iou of touching-edge boxes should be 0, got %f", iou(a, b))
	}
}

// ── nms ───────────────────────────────────────────────────────────────────────

func TestNMS_EmptyInput(t *testing.T) {
	kept := nms(nil, nil, 0.5)
	if len(kept) != 0 {
		t.Errorf("nms with empty input should return empty, got %v", kept)
	}
}

func TestNMS_SingleBox(t *testing.T) {
	boxes := [][4]float32{{0, 0, 10, 10}}
	scores := []float32{0.9}
	kept := nms(boxes, scores, 0.5)
	if len(kept) != 1 || kept[0] != 0 {
		t.Errorf("nms with single box should return [0], got %v", kept)
	}
}

func TestNMS_TwoNonOverlappingBoxes_BothKept(t *testing.T) {
	boxes := [][4]float32{
		{0, 0, 10, 10},
		{20, 20, 30, 30},
	}
	scores := []float32{0.9, 0.8}
	kept := nms(boxes, scores, 0.5)
	if len(kept) != 2 {
		t.Errorf("nms should keep both non-overlapping boxes, got %v", kept)
	}
}

func TestNMS_TwoOverlappingBoxes_OneSuppressed(t *testing.T) {
	// Boxes heavily overlap — same region
	boxes := [][4]float32{
		{0, 0, 10, 10},
		{1, 1, 11, 11},
	}
	scores := []float32{0.9, 0.8}
	kept := nms(boxes, scores, 0.5)
	if len(kept) != 1 {
		t.Errorf("nms should suppress overlapping box, got %v", kept)
	}
}
